package file

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

func TestDatalineDownloadServiceRequest(t *testing.T) {
	if GetDatalineFileDownloadInfo.Command() != CommandGetDatalineFileDownloadInfo ||
		CommandGetDatalineFileDownloadInfo != "OfflineFilleHandleSvr.pb_ftn_CMD_REQ_APPLY_DOWNLOAD-1200" {
		t.Fatalf("command = %q", GetDatalineFileDownloadInfo.Command())
	}
	if metadata := GetDatalineFileDownloadInfo.Metadata(); metadata != service.DefaultMetadata() {
		t.Fatalf("metadata = %+v", metadata)
	}
	firstPayload, err := GetDatalineFileDownloadInfo.Build(GetDatalineFileDownloadInfoInput{
		Uin: 10001, FileUuid: "file-uuid", OwnerType: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := wire.Unmarshal(acidifyschemas.MiscCmd0x346ApplyDownloadReqSchema, firstPayload)
	if err != nil {
		t.Fatal(err)
	}
	firstSeq := first["seq"].(int32)
	if firstSeq < 1 {
		t.Fatalf("seq = %d", firstSeq)
	}
	want := wire.Message{
		"cmd": int32(1200), "seq": firstSeq,
		"applyDownloadReq": wire.Message{
			"uin": int64(10001), "uuid": []byte("file-uuid"), "ownerType": int32(1),
		},
		"businessId": int32(38), "clientType": int32(104),
	}
	if !reflect.DeepEqual(first, want) {
		t.Fatalf("request = %#v, want %#v", first, want)
	}
	secondPayload, err := GetDatalineFileDownloadInfo.Build(GetDatalineFileDownloadInfoInput{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := wire.Unmarshal(acidifyschemas.MiscCmd0x346ApplyDownloadReqSchema, secondPayload)
	if err != nil {
		t.Fatal(err)
	}
	if second["seq"] != firstSeq+1 {
		t.Fatalf("second seq = %v, want %d", second["seq"], firstSeq+1)
	}
	request := second["applyDownloadReq"].(wire.Message)
	for _, key := range []string{"uin", "uuid", "ownerType"} {
		if _, present := request[key]; !present {
			t.Errorf("zero request field %q was elided: %#v", key, request)
		}
	}
	if request["uin"] != int64(0) || request["ownerType"] != int32(0) {
		t.Errorf("zero request values = %#v", request)
	}
	if uuid, ok := request["uuid"].([]byte); !ok || len(uuid) != 0 {
		t.Errorf("empty uuid = %#v", request["uuid"])
	}
}

func datalineDownloadResponse(t *testing.T, retCode int32, retMsg string, info wire.Message) []byte {
	t.Helper()
	body := wire.Message{"retCode": retCode}
	if retMsg != "" {
		body["retMsg"] = retMsg
	}
	if info != nil {
		body["downloadInfo"] = info
	}
	payload, err := wire.Marshal(acidifyschemas.MiscCmd0x346ApplyDownloadRespSchema, wire.Message{
		"cmd": int32(1200), "seq": int32(7), "applyDownloadResp": body,
	})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func TestDatalineDownloadResponseURLVariants(t *testing.T) {
	tests := []struct {
		name string
		info wire.Message
		want string
		path string
	}{
		{
			name: "https domain and port",
			info: wire.Message{
				"downloadKey": []byte{0xab}, "downloadIp": "1.2.3.4", "downloadDomain": "http.example",
				"port": int32(80), "downloadUrl": "files/a.bin", "downloadIpList": []string{"5.6.7.8", "9.9.9.9"},
				"cookie": "FTN5K-cookie", "httpsPort": int32(9443), "httpsDomain": "https.example",
				"downloadDns": "dns.example",
			},
			want: "https://https.example:9443/files/a.bin", path: "/files/a.bin",
		},
		{
			name: "https domain without port",
			info: wire.Message{"httpsDomain": "https.example", "downloadUrl": "/x"},
			want: "https://https.example/x", path: "/x",
		},
		{
			name: "download domain and port",
			info: wire.Message{"downloadDomain": "domain.example", "port": int32(8080), "downloadUrl": "p"},
			want: "http://domain.example:8080/p", path: "/p",
		},
		{
			name: "download domain no port",
			info: wire.Message{"downloadDomain": "domain.example", "downloadUrl": "/p"},
			want: "http://domain.example/p", path: "/p",
		},
		{
			name: "download dns",
			info: wire.Message{"downloadDns": "dns.example", "port": int32(80), "downloadUrl": "/p"},
			want: "http://dns.example:80/p", path: "/p",
		},
		{
			name: "download ip",
			info: wire.Message{"downloadIp": "1.2.3.4", "downloadUrl": "/p"},
			want: "http://1.2.3.4/p", path: "/p",
		},
		{
			name: "download ip list first",
			info: wire.Message{"downloadIpList": []string{"5.6.7.8", "9.9.9.9"}, "port": int32(81), "downloadUrl": "/p"},
			want: "http://5.6.7.8:81/p", path: "/p",
		},
		{
			name: "download key fallback path",
			info: wire.Message{"downloadDomain": "domain.example", "downloadKey": []byte{0xab, 0xcd}},
			want: "http://domain.example/?rkey=abcd", path: "/?rkey=abcd",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := GetDatalineFileDownloadInfo.Parse(datalineDownloadResponse(t, 0, "", test.info))
			if err != nil {
				t.Fatal(err)
			}
			if got.URL != test.want || got.DownloadURLPath != test.path {
				t.Fatalf("info = %+v, want url=%q path=%q", got, test.want, test.path)
			}
			if got.IPList == nil {
				t.Fatalf("IPList is nil: %+v", got)
			}
		})
	}
	full, err := GetDatalineFileDownloadInfo.Parse(datalineDownloadResponse(t, 0, "", wire.Message{
		"downloadKey": []byte{0xab}, "downloadIp": "1.2.3.4", "downloadDomain": "http.example",
		"port": int32(80), "downloadUrl": "files/a.bin", "downloadIpList": []string{"5.6.7.8", "9.9.9.9"},
		"cookie": "FTN5K-cookie", "httpsPort": int32(9443), "httpsDomain": "https.example",
		"downloadDns": "dns.example",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if full.URL != "https://https.example:9443/files/a.bin" || full.DownloadIP != "1.2.3.4" ||
		full.DownloadDomain != "http.example" || full.Port != 80 || full.HTTPSDomain != "https.example" ||
		full.HTTPSPort != 9443 || full.DownloadDNS != "dns.example" || full.Cookie != "FTN5K-cookie" ||
		full.DownloadKeyHex != "ab" || !reflect.DeepEqual(full.IPList, []string{"5.6.7.8", "9.9.9.9"}) {
		t.Fatalf("full info = %+v", full)
	}
}

func TestDatalineDownloadResponseErrors(t *testing.T) {
	_, err := GetDatalineFileDownloadInfo.Parse(datalineDownloadResponse(t, -5, "denied", nil))
	var serviceErr *service.ServiceException
	if !errors.As(err, &serviceErr) || serviceErr.Cmd != CommandGetDatalineFileDownloadInfo ||
		serviceErr.RetCode != -5 || serviceErr.Extra != "denied" {
		t.Fatalf("service err = %#v", err)
	}
	for _, info := range []wire.Message{
		{},
		{"downloadUrl": "/p"},
		{"downloadKey": []byte{}},
	} {
		_, err := GetDatalineFileDownloadInfo.Parse(datalineDownloadResponse(t, 0, "", info))
		if err == nil || !strings.Contains(err.Error(), "Empty download url info") {
			t.Errorf("info %#v err = %v", info, err)
		}
	}
	if _, err := GetDatalineFileDownloadInfo.Parse([]byte{0xff, 0xff}); err == nil {
		t.Fatal("accepted malformed response")
	}
}
