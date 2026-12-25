package highway

import (
	"errors"
	"fmt"
	"net/http"

	systemservice "github.com/wzaidev/gooq/protocol/service/system"
)

// SnowLumaSessionOptions configures an independent SnowLuma Highway session.
// Unlike Acidify's servers[1][0] policy, NewSnowLumaUploader retains every
// server supplied for service type 1 so strict retries can rotate candidates.
type SnowLumaSessionOptions struct {
	UIN         int64
	UINFunc     func() int64
	Client      *http.Client
	Concurrency int
}

// NewSnowLumaUploader constructs a full-candidate uploader from the real
// FetchHighwayInfo response. It does not invent destinations or use observations
// to expand the supplied set.
func NewSnowLumaUploader(result systemservice.FetchHighwayInfoResult, options SnowLumaSessionOptions) (*Uploader, error) {
	addresses := result.Servers[1]
	if len(addresses) == 0 {
		return nil, errors.New("highway: SnowLuma response has no servers[1] candidates")
	}
	servers := make([]Server, 0, len(addresses))
	for _, address := range addresses {
		if address.IP == "" || address.Port < 1 || address.Port > 65535 {
			return nil, fmt.Errorf("highway: invalid SnowLuma server %s:%d", address.IP, address.Port)
		}
		servers = append(servers, Server{Host: address.IP, Port: int(address.Port)})
	}
	return &Uploader{
		Host: servers[0].Host, Port: servers[0].Port,
		UIN: options.UIN, UINFunc: options.UINFunc,
		SigSession: append([]byte(nil), result.SigSession...),
		Client:     options.Client, Servers: servers,
		History: NewUploadNodeHistory(), Concurrency: options.Concurrency,
	}, nil
}
