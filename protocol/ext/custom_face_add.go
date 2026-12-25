package ext

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	BDHExpressionRoamService = "ImgStore.BDHExpressionRoam"
	HighwaySessionCommand    = "HttpConn.0x6ff_501"
)

type HighwayServer struct {
	Host string
	Port uint32
}

type HighwaySession struct {
	SigSession []byte
	SessionKey []byte
	Servers    []HighwayServer
}

func ipv4String(value uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d", value&0xff, (value>>8)&0xff, (value>>16)&0xff, (value>>24)&0xff)
}

func FetchHighwaySession(ctx context.Context, deps *Context, timeout ...time.Duration) (HighwaySession, error) {
	request, err := wire.Marshal(proton.HighwayHttpConn0x6FF501RequestSchema, wire.Message{
		"httpConn": wire.Message{
			"field1": int32(0), "field2": int32(0), "field3": int32(16), "field4": int32(1),
			"field6": int32(3), "serviceTypes": []uint32{1, 5, 10, 21}, "field9": int32(2),
			"field10": int32(9), "field11": int32(8), "ver": "1.0.1",
		},
	})
	if err != nil {
		return HighwaySession{}, err
	}
	result, err := deps.SendRawPacket(ctx, HighwaySessionCommand, request, timeout...)
	if err != nil {
		return HighwaySession{}, err
	}
	if !result.Success || !result.GotResponse || result.ResponseData == nil {
		if result.ErrorMessage != "" {
			return HighwaySession{}, fmt.Errorf("%s", result.ErrorMessage)
		}
		return HighwaySession{}, fmt.Errorf("HttpConn request failed")
	}
	response, err := wire.Unmarshal(proton.HighwayHttpConn0x6FF501ResponseSchema, result.ResponseData)
	if err != nil {
		return HighwaySession{}, err
	}
	body := Message(response, "httpConn")
	if body == nil {
		return HighwaySession{}, fmt.Errorf("HttpConn response body missing")
	}
	session := HighwaySession{SigSession: Bytes(body, "sigSession"), SessionKey: Bytes(body, "sessionKey"), Servers: []HighwayServer{}}
	if len(session.SigSession) == 0 {
		return HighwaySession{}, fmt.Errorf("HttpConn response missing sig_session")
	}
	seen := map[string]bool{}
	for _, info := range Messages(body, "serverInfos") {
		if Uint32(info, "serviceType") != 1 {
			continue
		}
		for _, address := range Messages(info, "serverAddrs") {
			ip, port := Uint32(address, "ip"), Uint32(address, "port")
			if ip == 0 || port == 0 || port > 65535 {
				continue
			}
			server := HighwayServer{Host: ipv4String(ip), Port: port}
			key := server.Host + ":" + strconv.FormatUint(uint64(port), 10)
			if !seen[key] {
				seen[key] = true
				session.Servers = append(session.Servers, server)
			}
		}
	}
	if len(session.Servers) == 0 {
		return HighwaySession{}, fmt.Errorf("HttpConn response has no upload servers")
	}
	return session, nil
}

type AddCustomFaceParams struct {
	UIN        string
	ImageBytes []byte
	// HTTPClient is optional and primarily useful for isolated tests or clients
	// with custom transport policy. http.DefaultClient is used when nil.
	HTTPClient *http.Client
}

func BuildBDHExpressionRoamRequest(uin string, image []byte) ([]byte, string, error) {
	account, err := strconv.ParseUint(uin, 10, 64)
	if err != nil {
		return nil, "", err
	}
	digest := md5.Sum(image)
	emojiID := uin + "_0_0_0_" + strings.ToUpper(hex.EncodeToString(digest[:])) + "_0_0"
	body, err := wire.Marshal(proton.OidbActionsBaseBDHExpressionRoamReqSchema, wire.Message{
		"field1": uint32(3), "field2": uint32(1),
		"inner": wire.Message{
			"field1": uint32(0), "uin": account, "field3": uint32(0), "md5": digest[:],
			"filesize": uint32(len(image)), "field7": uint32(2), "field8": uint32(0), "field9": uint32(1),
			"ver": "1.0.0", "field16": uint32(1),
		},
		"field7": uint32(9),
		"tail": wire.Message{
			"inner": wire.Message{"field1": uint32(0), "field2": uint32(0), "field3": "0"}, "field2": uint32(1),
		},
	})
	return body, emojiID, err
}

func PackHighwayFrame(head, body []byte) []byte {
	frame := make([]byte, 9+len(head)+len(body)+1)
	frame[0] = 0x28
	binary.BigEndian.PutUint32(frame[1:5], uint32(len(head)))
	binary.BigEndian.PutUint32(frame[5:9], uint32(len(body)))
	copy(frame[9:], head)
	copy(frame[9+len(head):], body)
	frame[len(frame)-1] = 0x29
	return frame
}

func InvokeAddCustomFace(ctx context.Context, deps *Context, p AddCustomFaceParams, timeout ...time.Duration) (string, error) {
	digest := md5.Sum(p.ImageBytes)
	session, err := FetchHighwaySession(ctx, deps, timeout...)
	if err != nil {
		return "", err
	}
	server := session.Servers[0]
	requestBody, emojiID, err := BuildBDHExpressionRoamRequest(p.UIN, p.ImageBytes)
	if err != nil {
		return "", err
	}
	result, err := deps.SendRawPacket(ctx, BDHExpressionRoamService, requestBody, timeout...)
	if err != nil {
		return "", err
	}
	if !result.GotResponse {
		if result.ErrorMessage != "" {
			return "", fmt.Errorf("%s", result.ErrorMessage)
		}
		return "", fmt.Errorf("BDHExpressionRoam: no response")
	}
	if !result.Success {
		if result.ErrorMessage != "" {
			return "", fmt.Errorf("%s", result.ErrorMessage)
		}
		return "", fmt.Errorf("BDHExpressionRoam: send failed")
	}
	response, err := wire.Unmarshal(proton.OidbActionsBaseBDHExpressionRoamRespSchema, result.ResponseData)
	if err != nil {
		return "", err
	}
	token := Bytes(Message(response, "inner"), "token")
	if len(token) == 0 {
		return "", fmt.Errorf("BDHExpressionRoam: response missing token (field8)")
	}
	head, err := wire.Marshal(proton.OidbActionsBaseFavEmojiHighwayHeadSchema, wire.Message{
		"baseHead": wire.Message{
			"version": uint32(1), "uin": p.UIN, "command": "PicUp.DataUp", "seq": uint32(1),
			"retryTimes": uint32(0), "filesize": uint64(len(p.ImageBytes)), "dataFlag": uint32(16), "commandId": uint32(9),
		},
		"segHead": wire.Message{
			"serviceId": uint32(0), "filesize": uint64(len(p.ImageBytes)), "dataOffset": uint64(0),
			"dataLength": uint64(len(p.ImageBytes)), "serviceTicket": token, "md5": digest[:], "fileMd5": digest[:],
		},
		"emojiIdWrap": wire.Message{"emojiId": emojiID}, "field4": uint32(0), "field8": uint32(9),
	})
	if err != nil {
		return "", err
	}
	frame := PackHighwayFrame(head, p.ImageBytes)
	url := fmt.Sprintf("http://%s:%d/cgi-bin/httpconn?htcmd=0x6FF0087&uin=%s", server.Host, server.Port, p.UIN)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(frame))
	if err != nil {
		return "", err
	}
	request.Header.Set("Accept", "*/*")
	request.Header.Set("Connection", "Keep-Alive")
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; MSIE 10.0; Windows NT 6.2)")
	request.Header.Set("Cache-Control", "no-cache")
	request.Header.Set("Pragma", "no-cache")
	client := p.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	httpResponse, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer httpResponse.Body.Close()
	_, _ = io.Copy(io.Discard, httpResponse.Body)
	if httpResponse.StatusCode < 200 || httpResponse.StatusCode >= 300 {
		return "", fmt.Errorf("highway upload failed: HTTP %d", httpResponse.StatusCode)
	}
	return emojiID, nil
}
