package ext

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

type Ntv2UploadRequestParams struct {
	OIDBCmd             int32
	IsGroup             bool
	TargetIDOrUID       any
	TempGroupID         *uint64
	RequestID           uint32
	BusinessType        uint32
	UploadInfo          []wire.Message
	CompatQmsgSceneType uint32
	ExtBizInfo          wire.Message
	TryFast             bool
	ClientRandomID      uint64
	Label               string
}

func numericTarget(value any) (uint64, error) {
	switch target := value.(type) {
	case string:
		return strconv.ParseUint(target, 10, 64)
	case uint64:
		return target, nil
	case uint32:
		return uint64(target), nil
	case uint:
		return uint64(target), nil
	case int:
		if target < 0 {
			return 0, fmt.Errorf("negative target")
		}
		return uint64(target), nil
	case int64:
		if target < 0 {
			return 0, fmt.Errorf("negative target")
		}
		return uint64(target), nil
	default:
		return 0, fmt.Errorf("invalid numeric target %T", value)
	}
}

func targetString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

func DeserializeNtv2Upload(body wire.Message, label string) (wire.Message, error) {
	if label == "" {
		label = "media"
	}
	if body == nil {
		return nil, fmt.Errorf("%s upload response body missing", label)
	}
	head := Message(body, "respHead")
	if Uint32(head, "retCode") != 0 {
		message := label + " upload failed"
		if Has(head, "message") {
			message = String(head, "message")
		}
		return nil, fmt.Errorf("%s", message)
	}
	upload := Message(body, "upload")
	if upload == nil {
		return nil, fmt.Errorf("%s upload response body missing", label)
	}
	if Message(upload, "msgInfo") == nil {
		return nil, fmt.Errorf("upload response missing msgInfo")
	}
	return upload, nil
}

var Ntv2UploadRequest = func() *ExtensionService[*Context, Ntv2UploadRequestParams, wire.Message] {
	service := NewExtensionService(NewOidbCallSpec(0, 100,
		proton.HighwayNTV2UploadRichMediaReqSchema, proton.HighwayNTV2UploadRichMediaRespSchema,
		func(_ context.Context, _ *Context, p Ntv2UploadRequestParams) (wire.Message, error) {
			var routingHead []byte
			if p.TempGroupID != nil {
				target, ok := p.TargetIDOrUID.(string)
				if p.IsGroup || *p.TempGroupID == 0 || *p.TempGroupID > maxSafeInteger || !ok || strings.TrimSpace(target) == "" {
					return nil, fmt.Errorf("invalid temp-session image upload context")
				}
				encoded, err := wire.Marshal(proton.ActionRoutingHeadSchema, wire.Message{
					"grpTmp": wire.Message{"groupUin": *p.TempGroupID, "toUid": target},
				})
				if err != nil {
					return nil, err
				}
				routingHead = encoded
			}
			scene := wire.Message{
				"requestType": uint32(2), "businessType": p.BusinessType,
			}
			if p.IsGroup {
				group, err := numericTarget(p.TargetIDOrUID)
				if err != nil {
					return nil, err
				}
				scene["sceneType"] = uint32(2)
				scene["group"] = wire.Message{"groupUin": uint32(group)}
			} else {
				scene["sceneType"] = uint32(1)
				c2c := wire.Message{"accountType": uint32(2), "targetUid": targetString(p.TargetIDOrUID)}
				if routingHead != nil {
					c2c["routingHead"] = routingHead
				}
				scene["c2c"] = c2c
			}
			return wire.Message{
				"reqHead": wire.Message{
					"common": wire.Message{"requestId": p.RequestID, "command": uint32(100)},
					"scene":  scene, "client": wire.Message{"agentType": uint32(2)},
				},
				"upload": wire.Message{
					"uploadInfo": p.UploadInfo, "tryFastUploadCompleted": p.TryFast, "srvSendMsg": false,
					"clientRandomId": p.ClientRandomID, "compatQmsgSceneType": p.CompatQmsgSceneType,
					"extBizInfo": p.ExtBizInfo, "clientSeq": uint32(0), "noNeedCompatMsg": false,
				},
			}, nil
		},
		func(_ context.Context, _ *Context, body wire.Message) (wire.Message, error) {
			return DeserializeNtv2Upload(body, "media")
		}))
	service.Spec.UINForm = true
	service.Spec.ResolveCommand = func(p Ntv2UploadRequestParams, _ *Context) int32 { return p.OIDBCmd }
	service.InvokeFunc = func(ctx context.Context, deps *Context, p Ntv2UploadRequestParams, timeout ...time.Duration) (wire.Message, error) {
		spec := *service.Spec
		spec.Deserialize = func(_ context.Context, _ *Context, body wire.Message) (wire.Message, error) {
			return DeserializeNtv2Upload(body, p.Label)
		}
		return InvokeOidb(ctx, deps, &spec, p, timeout...)
	}
	return service
}()
