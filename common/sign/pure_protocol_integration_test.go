package sign

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/protocol/service/group"
	"github.com/wzaidev/gooq/protocol/system"
	"github.com/wzaidev/gooq/retry"
	"github.com/wzaidev/gooq/signer"
	"github.com/wzaidev/gooq/wire"
)

func TestPureHTTPDispatcherNativeSecureInfoTEA(t *testing.T) {
	// Native provenance: pure-http-diff-run7-observed-20261215/records.json,
	// observed-0. Its native backend returned this signature with empty token and
	// extra for command/body/C/entropy above. Compare the complete protobuf value
	// recovered from field 24, not merely the 48-byte signature.
	nativeBody := pureProtocolHex(t, pureProtocolNativeBodyHex)
	nativeSignature := pureProtocolHex(t, pureProtocolNativeSignatureHex)
	nativeSecureInfo := pureProtocolHex(t, pureProtocolNativeSecureHex)
	server, _ := newPureProtocolLoopback(t, 0, false)
	for _, provider := range newPureProtocolProviders(t, server) {
		t.Run(provider.name, func(t *testing.T) {
			for _, requestType := range []system.RequestType{system.RequestD2Auth, system.RequestSimple} {
				t.Run(map[system.RequestType]string{system.RequestD2Auth: "protocol12", system.RequestSimple: "protocol13"}[requestType], func(t *testing.T) {
					sender := &pureProtocolSender{parameters: pureProtocolParameters(t)}
					dispatcher := service.NewDispatcher(
						sender, DispatcherSigner(provider.SignProvider),
						service.WithSequenceAllocator(service.NewSequenceAllocator(1)),
					)
					if err := service.CallNoOutput(context.Background(), dispatcher, newPureProtocolNativeService(requestType), nativeBody); err != nil {
						t.Fatal(err)
					}
					if len(sender.requests) != 1 || len(sender.frames) != 1 {
						t.Fatalf("SSO sends/frames = %d/%d, want 1/1", len(sender.requests), len(sender.frames))
					}
					decoded := decodePureProtocolRequest(t, sender.frames[0], sender.parameters)
					wantProtocol := uint32(12)
					if requestType == system.RequestSimple {
						wantProtocol = 13
					}
					if decoded.Protocol != wantProtocol || decoded.EncryptType != system.EncryptWithD2Key ||
						decoded.Sequence != 1 || decoded.Command != pureProtocolNativeCommand ||
						decoded.UIN != "10001" || !bytes.Equal(decoded.Payload, nativeBody) {
						t.Fatalf("decoded SSO request mismatch: %+v", decoded)
					}
					if requestType == system.RequestD2Auth {
						if decoded.SubAppID != sender.parameters.SubAppId || decoded.CurrentVersion != signer.Version54395 ||
							decoded.GUID != pureProtocolGUID || !bytes.Equal(decoded.D2, sender.parameters.D2) {
							t.Fatalf("decoded protocol 12 header mismatch: %+v", decoded)
						}
					}

					reserved := mustPureProtocolFields(t, decoded.Reserved)
					if got, want := pureProtocolFieldNumbers(reserved), []int{15, 16, 21, 24, 26}; !reflect.DeepEqual(got, want) {
						t.Fatalf("SsoReserved field order = %v, want %v (raw %x)", got, want, decoded.Reserved)
					}
					if got := string(findPureProtocolField(t, reserved, 15).Bytes); got != sender.parameters.Trace {
						t.Fatalf("trace = %q", got)
					}
					if got := string(findPureProtocolField(t, reserved, 16).Bytes); got != sender.parameters.Uid {
						t.Fatalf("uid = %q", got)
					}
					if got := findPureProtocolField(t, reserved, 21).Varint; got != 32 {
						t.Fatalf("msgType = %d, want 32", got)
					}
					if got := findPureProtocolField(t, reserved, 26).Varint; got != 54395 {
						t.Fatalf("ntCoreVersion = %d", got)
					}

					secureBytes := findPureProtocolField(t, reserved, 24).Bytes
					if !bytes.Equal(secureBytes, nativeSecureInfo) {
						t.Fatalf("field 24 secureInfo differs from native\n pure: %x\nnative: %x", secureBytes, nativeSecureInfo)
					}
					secure := mustPureProtocolFields(t, secureBytes)
					if got, want := pureProtocolFieldNumbers(secure), []int{1, 2, 3}; !reflect.DeepEqual(got, want) {
						t.Fatalf("secureInfo field order = %v, want %v (raw %x)", got, want, secureBytes)
					}
					if got := findPureProtocolField(t, secure, 1).Bytes; !bytes.Equal(got, nativeSignature) {
						t.Fatalf("sign = %x, want native %x", got, nativeSignature)
					}
					for _, number := range []int{2, 3} {
						field := findPureProtocolField(t, secure, number)
						if field.Wire != 2 || len(field.Bytes) != 0 {
							t.Fatalf("secureInfo field %d = wire %d, %x; want present empty bytes", number, field.Wire, field.Bytes)
						}
					}
					t.Logf(
						"provider=%s protocol=%d observed_C=%s payload_sha256=%x secureInfo_sha256=%x reserved_sha256=%x decrypted_SSO_sha256=%x",
						provider.name, decoded.Protocol, pureProtocolObservedCHex,
						sha256.Sum256(decoded.Payload), sha256.Sum256(secureBytes),
						sha256.Sum256(decoded.Reserved), sha256.Sum256(decoded.Plain),
					)
				})
			}
		})
	}
}

func TestPureHTTPRealOIDBServicePayload(t *testing.T) {
	server, httpLog := newPureProtocolLoopback(t, 0, false)
	for _, provider := range newPureProtocolProviders(t, server) {
		t.Run(provider.name, func(t *testing.T) {
			sender := &pureProtocolSender{parameters: pureProtocolParameters(t)}
			sender.respond = func(request system.PacketRequest) (system.SsoResponse, error) {
				envelope, err := service.DecodeOIDBEnvelope(request.Payload)
				if err != nil {
					return system.SsoResponse{}, err
				}
				if envelope.Command != 0x88d || envelope.Service != 0 {
					t.Fatalf("OIDB envelope = %+v", envelope)
				}
				inner, err := wire.Unmarshal(acidifyschemas.OidbFetchGroupExtraInfoReqSchema, envelope.Body)
				if err != nil {
					return system.SsoResponse{}, err
				}
				config, _ := inner["config"].(wire.Message)
				if groupUin, _ := config["groupUin"].(int64); groupUin != 98765 {
					t.Fatalf("OIDB groupUin = %d", groupUin)
				}
				responseBody, err := wire.Marshal(acidifyschemas.OidbFetchGroupExtraInfoRespSchema, wire.Message{})
				if err != nil {
					return system.SsoResponse{}, err
				}
				responseEnvelope, err := service.EncodeOIDBEnvelope(0x88d, 0, responseBody, false)
				if err != nil {
					return system.SsoResponse{}, err
				}
				return system.SsoResponse{Command: request.Command, Sequence: request.Sequence, Response: responseEnvelope}, nil
			}
			dispatcher := service.NewDispatcher(
				sender, DispatcherSigner(provider.SignProvider),
				service.WithSequenceAllocator(service.NewSequenceAllocator(73)),
			)
			result, err := service.Call(
				context.Background(), dispatcher, group.NewFetchGroupExtraInfoService(),
				group.FetchGroupExtraInfoInput{GroupUin: 98765},
			)
			if err != nil {
				t.Fatal(err)
			}
			if result.LatestMessageSeq != 0 || result.MsgMask != group.GroupMsgMaskNotify {
				t.Fatalf("OIDB result = %+v", result)
			}
			if len(sender.requests) != 1 || sender.requests[0].Command != "OidbSvcTrpcTcp.0x88d_0" || sender.requests[0].Sequence != 73 {
				t.Fatalf("real service request = %+v", sender.requests)
			}
			decoded := decodePureProtocolRequest(t, sender.frames[0], sender.parameters)
			if !bytes.Equal(decoded.Payload, sender.requests[0].Payload) {
				t.Fatal("decrypted SSO payload differs from dispatcher service payload")
			}
			httpRequests := httpLog.Requests()
			if len(httpRequests) == 0 {
				t.Fatal("real OIDB service did not reach pure HTTP signer")
			}
			signed := decodePureProtocolSignedHTTP(t, httpRequests[len(httpRequests)-1])
			if signed.Command != sender.requests[0].Command || signed.Sequence != 73 || !bytes.Equal(signed.Payload, sender.requests[0].Payload) {
				t.Fatalf("signer input does not match complete service payload: %+v", signed)
			}
			if provider.name == "lagrange-v2" && (signed.QUA != pureProtocolQUA || signed.GUID != pureProtocolGUID || signed.UIN != 10001) {
				t.Fatalf("Lagrange identity = QUA %q GUID %q UIN %d", signed.QUA, signed.GUID, signed.UIN)
			}
			reserved := mustPureProtocolFields(t, decoded.Reserved)
			secure := mustPureProtocolFields(t, findPureProtocolField(t, reserved, 24).Bytes)
			if got, want := pureProtocolFieldNumbers(secure), []int{1, 2, 3}; !reflect.DeepEqual(got, want) {
				t.Fatalf("real OIDB secureInfo fields = %v, want %v", got, want)
			}
			t.Logf("provider=%s real_service=FetchGroupExtraInfo payload_bytes=%d signed_sequence=%d", provider.name, len(signed.Payload), signed.Sequence)
		})
	}
}

func TestPureHTTPLinux94CommandWhitelist(t *testing.T) {
	if got := len(linuxCommandWhitelist); got != 94 {
		t.Fatalf("Linux whitelist size = %d, want 94", got)
	}
	commands := make([]string, 0, len(linuxCommandWhitelist))
	for command := range linuxCommandWhitelist {
		commands = append(commands, command)
	}
	sort.Strings(commands)
	for _, name := range pureProtocolProviderNames {
		t.Run(name, func(t *testing.T) {
			server, httpLog := newPureProtocolLoopback(t, 0, false)
			selected := selectPureProtocolProvider(t, newPureProtocolProviders(t, server), name)
			sender := &pureProtocolSender{parameters: pureProtocolParameters(t)}
			dispatcher := service.NewDispatcher(sender, DispatcherSigner(selected), service.WithSequenceAllocator(service.NewSequenceAllocator(1)))
			for i, command := range commands {
				svc := service.NewNoOutputService(command, func(payload []byte) ([]byte, error) { return bytes.Clone(payload), nil })
				if err := service.CallNoOutput(context.Background(), dispatcher, svc, []byte{0xde, 0xad, byte(i)}); err != nil {
					t.Fatalf("whitelisted command %q: %v", command, err)
				}
				secure := sender.requests[i].SsoSecureInfo
				if secure == nil || len(secure["sign"].([]byte)) == 0 || len(secure["token"].([]byte)) != 0 || len(secure["extra"].([]byte)) != 0 {
					t.Fatalf("whitelisted command %q secureInfo = %#v", command, secure)
				}
			}
			if got := len(httpLog.Requests()); got != 94 {
				t.Fatalf("pure HTTP requests = %d, want 94", got)
			}
			for _, command := range []string{"local.synthetic", "WTLOGIN.LOGIN", "OidbSvcTrpcTcp.0x88d_00"} {
				before := len(httpLog.Requests())
				svc := service.NewNoOutputService(command, func([]byte) ([]byte, error) { return []byte{0x01}, nil })
				if err := service.CallNoOutput(context.Background(), dispatcher, svc, []byte{0x01}); err != nil {
					t.Fatalf("unsigned-by-policy command %q: %v", command, err)
				}
				if got := len(httpLog.Requests()); got != before {
					t.Fatalf("non-whitelisted command %q caused HTTP request", command)
				}
				last := sender.requests[len(sender.requests)-1]
				if last.SsoSecureInfo != nil {
					t.Fatalf("non-whitelisted command %q had secureInfo %#v", command, last.SsoSecureInfo)
				}
				decoded := decodePureProtocolRequest(t, sender.frames[len(sender.frames)-1], sender.parameters)
				for _, field := range mustPureProtocolFields(t, decoded.Reserved) {
					if field.Number == 24 {
						t.Fatalf("non-whitelisted command %q emitted field 24", command)
					}
				}
			}
			t.Logf("provider=%s whitelist_signed=94/94 unsigned_counterexamples=3 total_SSO=%d", name, len(sender.requests))
		})
	}
}

func TestPureHTTPRetryUsesFreshSequence(t *testing.T) {
	for _, name := range pureProtocolProviderNames {
		t.Run(name, func(t *testing.T) {
			server, httpLog := newPureProtocolLoopback(t, 1, false)
			selected := selectPureProtocolProvider(t, newPureProtocolProviders(t, server), name)
			sender := &pureProtocolSender{parameters: pureProtocolParameters(t)}
			dispatcher := service.NewDispatcher(sender, DispatcherSigner(selected), service.WithSequenceAllocator(service.NewSequenceAllocator(700)))
			attempts, retryNotices := 0, 0
			_, err := retry.Do(context.Background(), retry.Policy{MaxAttempts: 2, Multiplier: 1}, nil,
				func(int, error, time.Duration) { retryNotices++ },
				func(int) (struct{}, error) {
					attempts++
					err := service.CallNoOutput(context.Background(), dispatcher, newPureProtocolNativeService(system.RequestD2Auth), pureProtocolHex(t, pureProtocolNativeBodyHex))
					return struct{}{}, err
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			if attempts != 2 || retryNotices != 1 || len(sender.requests) != 1 {
				t.Fatalf("attempts/retries/SSO = %d/%d/%d, want 2/1/1", attempts, retryNotices, len(sender.requests))
			}
			requests := httpLog.Requests()
			if len(requests) != 2 {
				t.Fatalf("HTTP attempts = %d, want 2", len(requests))
			}
			first := decodePureProtocolSignedHTTP(t, requests[0])
			second := decodePureProtocolSignedHTTP(t, requests[1])
			if first.Sequence != 700 || second.Sequence != 701 || sender.requests[0].Sequence != 701 {
				t.Fatalf("retry sequences = %d, %d, SSO %d; want 700, 701, 701", first.Sequence, second.Sequence, sender.requests[0].Sequence)
			}
			if !bytes.Equal(first.Payload, second.Payload) || first.Command != second.Command {
				t.Fatal("retry changed the service command or payload")
			}
			t.Logf("provider=%s first_HTTP=503 first_SSO=0 retry_sequences=700,701 final_SSO=1", name)
		})
	}
}

func TestPureHTTPCancellationStopsRetryAndSend(t *testing.T) {
	for _, name := range pureProtocolProviderNames {
		t.Run(name, func(t *testing.T) {
			// Each provider needs its own blocked first request and pure backend.
			blockedServer, blockedLog := newPureProtocolLoopback(t, 0, true)
			selected := selectPureProtocolProvider(t, newPureProtocolProviders(t, blockedServer), name)
			sender := &pureProtocolSender{parameters: pureProtocolParameters(t)}
			dispatcher := service.NewDispatcher(sender, DispatcherSigner(selected), service.WithSequenceAllocator(service.NewSequenceAllocator(900)))
			ctx, cancel := context.WithCancel(context.Background())
			attempts := 0
			done := make(chan error, 1)
			go func() {
				_, err := retry.Do(ctx, retry.Policy{MaxAttempts: 3, InitialDelay: time.Hour, MaxDelay: time.Hour, Multiplier: 1}, nil, nil,
					func(int) (struct{}, error) {
						attempts++
						err := service.CallNoOutput(ctx, dispatcher, newPureProtocolNativeService(system.RequestD2Auth), []byte{1, 2, 3, 4})
						return struct{}{}, err
					},
				)
				done <- err
			}()
			select {
			case <-blockedLog.started:
				cancel()
			case <-time.After(2 * time.Second):
				cancel()
				t.Fatal("blocked signer was not reached")
			}
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation error = %v", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("cancellation did not interrupt signer")
			}
			if attempts != 1 || len(blockedLog.Requests()) != 1 || len(sender.requests) != 0 {
				t.Fatalf("attempts/HTTP/SSO = %d/%d/%d, want 1/1/0", attempts, len(blockedLog.Requests()), len(sender.requests))
			}
			t.Logf("provider=%s cancelled_in_flight_HTTP=1 retry_attempts=1 SSO=0", name)
		})
	}
}

func TestPureHTTPVersionAndQUAFailClosed(t *testing.T) {
	t.Run("legacy version mismatch", func(t *testing.T) {
		server, _ := newPureProtocolLoopback(t, 0, false)
		provider, err := NewBareLoaderAuthenticatedLegacySignProvider(server.URL+"/", pureProtocolToken, signer.Version39038, pureProtocolQUA, server.Client())
		if err != nil {
			t.Fatal(err)
		}
		sender := &pureProtocolSender{parameters: pureProtocolParameters(t)}
		dispatcher := service.NewDispatcher(sender, DispatcherSigner(provider), service.WithSequenceAllocator(service.NewSequenceAllocator(1)))
		err = service.CallNoOutput(context.Background(), dispatcher, newPureProtocolNativeService(system.RequestD2Auth), []byte{1, 2, 3, 4})
		if !errors.Is(err, ErrVersionMismatch) {
			t.Fatalf("version mismatch error = %v", err)
		}
		if len(sender.requests) != 0 {
			t.Fatal("version mismatch emitted an SSO packet")
		}
	})
	t.Run("Lagrange QUA profile mismatch", func(t *testing.T) {
		server, _ := newPureProtocolLoopback(t, 0, false)
		provider, err := NewBareLoaderLagrangeUrlSignProvider(server.URL, pureProtocolToken, 10001, pureProtocolGUID, "V1_LNX_NQ_3.2.19_39038_GW_B", server.Client())
		if err != nil {
			t.Fatal(err)
		}
		sender := &pureProtocolSender{parameters: pureProtocolParameters(t)}
		dispatcher := service.NewDispatcher(sender, DispatcherSigner(provider), service.WithSequenceAllocator(service.NewSequenceAllocator(1)))
		err = service.CallNoOutput(context.Background(), dispatcher, newPureProtocolNativeService(system.RequestD2Auth), []byte{1, 2, 3, 4})
		var signError *service.UrlSignException
		if !errors.As(err, &signError) || signError.Code != 400 {
			t.Fatalf("QUA mismatch error = %v, want HTTP 400 sign exception", err)
		}
		if len(sender.requests) != 0 {
			t.Fatal("QUA mismatch emitted an SSO packet")
		}
	})
}

func TestSecureInfoNilEmptyFieldsMatchNativeHTTPShape(t *testing.T) {
	// Counterexample for the old implementation: system.Secure(nativeSign, nil,
	// nil) marshaled only field 1, while the real native HTTP response decodes
	// empty token/extra into present fields 2 and 3. The required bytes are the
	// native golden above, not an implementation-derived expectation.
	secure := system.Secure(pureProtocolHex(t, pureProtocolNativeSignatureHex), nil, nil)
	encoded, err := wire.Marshal(system.SecureInfo, secure)
	if err != nil {
		t.Fatal(err)
	}
	if want := pureProtocolHex(t, pureProtocolNativeSecureHex); !bytes.Equal(encoded, want) {
		t.Fatalf("nil token/extra protobuf mismatch\n got: %x\nwant: %x", encoded, want)
	}
	fields := mustPureProtocolFields(t, encoded)
	if got, want := pureProtocolFieldNumbers(fields), []int{1, 2, 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("nil token/extra field order = %v, want %v", got, want)
	}
}
