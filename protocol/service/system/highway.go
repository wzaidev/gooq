package systemservice

import (
	"fmt"

	acidifyschemas "github.com/wzaidev/gooq/protocol/schemas/acidify"
	"github.com/wzaidev/gooq/protocol/service"
	"github.com/wzaidev/gooq/wire"
)

const CommandFetchHighwayInfo = "HttpConn.0x6ff_501"

// HighwayServer is one typed host/port pair from FetchHighwayInfo.
type HighwayServer struct {
	IP   string
	Port int32
}

// FetchHighwayInfoResult contains the Highway session and addresses grouped by
// service type. If a response repeats a service type, its last address list
// replaces the previous one, matching Acidify's map assignment.
type FetchHighwayInfoResult struct {
	SigSession []byte
	Servers    map[int32][]HighwayServer
}

// FetchHighwayInfo constructs the Highway discovery operation using the UIN
// and A2 login ticket held by the client.
func FetchHighwayInfo(uin int64, a2 []byte) *service.FuncService[service.NoInput, FetchHighwayInfoResult] {
	// A2 is non-null in Acidify. Starting from a non-nil empty slice preserves
	// loginSigTicket's presence even when the ticket itself is empty.
	loginSigTicket := append([]byte{}, a2...)
	return service.NewService(CommandFetchHighwayInfo, func(service.NoInput) ([]byte, error) {
		return wire.Marshal(acidifyschemas.MessageMediaFetchHighwayInfoReqSchema, wire.Message{
			"reqBody": wire.Message{
				"uin":            uin,
				"idcId":          int32(0),
				"appid":          int32(16),
				"loginSigType":   int32(1),
				"loginSigTicket": loginSigTicket,
				"requestFlag":    int32(3),
				"serviceTypes":   []int32{1, 5, 10, 21},
				"bid":            int32(2),
				"field9":         int32(9),
				"field10":        int32(8),
				"field11":        int32(0),
				"version":        "1.0.1",
			},
		})
	}, parseFetchHighwayInfo)
}

func parseFetchHighwayInfo(payload []byte) (FetchHighwayInfoResult, error) {
	response, err := wire.Unmarshal(acidifyschemas.MessageMediaFetchHighwayInfoRespSchema, payload)
	if err != nil {
		return FetchHighwayInfoResult{}, err
	}
	body := childMessage(response, "respBody")
	sigSession, _ := body["sigSession"].([]byte)
	result := FetchHighwayInfoResult{
		SigSession: append([]byte(nil), sigSession...),
		Servers:    make(map[int32][]HighwayServer),
	}
	for _, serverAddresses := range childMessages(body, "addrs") {
		serviceType, _ := serverAddresses["serviceType"].(int32)
		addresses := childMessages(serverAddresses, "addrs")
		servers := make([]HighwayServer, 0, len(addresses))
		for _, address := range addresses {
			ip, _ := address["ip"].(uint32)
			port, _ := address["port"].(int32)
			servers = append(servers, HighwayServer{
				IP: fmt.Sprintf("%d.%d.%d.%d",
					ip&0xff, (ip>>8)&0xff, (ip>>16)&0xff, (ip>>24)&0xff),
				Port: port,
			})
		}
		result.Servers[serviceType] = servers
	}
	return result, nil
}
