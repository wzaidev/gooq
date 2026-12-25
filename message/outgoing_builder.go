package message

import (
	"bytes"
	"encoding/json"
)

// OutgoingMessageBuilder collects outgoing segments. Methods return the builder
// to permit chaining; returning it is optional and has no effect on ownership.
type OutgoingMessageBuilder struct {
	Segments []OutgoingSegment
}

// BotOutgoingMessageBuilder preserves the Kotlin public model name.
type BotOutgoingMessageBuilder = OutgoingMessageBuilder

func NewOutgoingMessageBuilder() *OutgoingMessageBuilder {
	return &OutgoingMessageBuilder{Segments: make([]OutgoingSegment, 0)}
}

func NewBotOutgoingMessageBuilder() *BotOutgoingMessageBuilder {
	return NewOutgoingMessageBuilder()
}

func (b *OutgoingMessageBuilder) Add(segment OutgoingSegment) *OutgoingMessageBuilder {
	b.Segments = append(b.Segments, segment)
	return b
}

func (b *OutgoingMessageBuilder) Text(text string) *OutgoingMessageBuilder {
	return b.Add(OutgoingText{Text: text})
}

func (b *OutgoingMessageBuilder) Mention(uin *int64, name string) *OutgoingMessageBuilder {
	return b.Add(OutgoingMention{UIN: uin, Name: name})
}

// Face uses isLarge=false when omitted.
func (b *OutgoingMessageBuilder) Face(faceID int32, isLarge ...bool) *OutgoingMessageBuilder {
	large := len(isLarge) != 0 && isLarge[0]
	return b.Add(OutgoingFace{FaceID: faceID, IsLarge: large})
}

func (b *OutgoingMessageBuilder) Reply(sequence int64) *OutgoingMessageBuilder {
	return b.Add(OutgoingReply{Sequence: sequence})
}

func (b *OutgoingMessageBuilder) Image(
	raw MediaSource, format ImageFormat, width, height int32, subType ImageSubType, summary string,
) *OutgoingMessageBuilder {
	return b.Add(OutgoingImage{
		Raw: raw, Format: format, Width: width, Height: height, SubType: subType, Summary: summary,
	})
}

// ImageDefault applies Acidify's NORMAL and [图片] defaults.
func (b *OutgoingMessageBuilder) ImageDefault(
	raw MediaSource, format ImageFormat, width, height int32,
) *OutgoingMessageBuilder {
	return b.Image(raw, format, width, height, ImageSubTypeNormal, "[图片]")
}

func (b *OutgoingMessageBuilder) Record(rawSilk MediaSource, duration int64) *OutgoingMessageBuilder {
	return b.Add(OutgoingRecord{RawSilk: rawSilk, Duration: duration})
}

func (b *OutgoingMessageBuilder) Video(
	raw MediaSource, width, height int32, duration int64, thumb MediaSource, thumbFormat ImageFormat,
) *OutgoingMessageBuilder {
	return b.Add(OutgoingVideo{
		Raw: raw, Width: width, Height: height, Duration: duration, Thumb: thumb, ThumbFormat: thumbFormat,
	})
}

// Forward appends a forward segment with Acidify's title/preview/summary/prompt
// defaults. Use Add with a customized OutgoingForward to override them.
func (b *OutgoingMessageBuilder) Forward(nodes []OutgoingForwardNode) *OutgoingMessageBuilder {
	return b.Add(NewOutgoingForward(nodes))
}

// ForwardBuilder is a callback-oriented equivalent of Kotlin's Forward DSL.
type ForwardBuilder struct{ Nodes []OutgoingForwardNode }

func (b *OutgoingMessageBuilder) ForwardFunc(build func(*ForwardBuilder)) *OutgoingMessageBuilder {
	forward := &ForwardBuilder{Nodes: make([]OutgoingForwardNode, 0)}
	if build != nil {
		build(forward)
	}
	return b.Forward(forward.Nodes)
}

// Node builds one forward node. With no timestamp it uses time.Now().Unix();
// one explicit timestamp is preserved, including zero.
func (b *ForwardBuilder) Node(
	senderUIN int64, senderName string, build func(*OutgoingMessageBuilder), timestamp ...int64,
) {
	message := NewOutgoingMessageBuilder()
	if build != nil {
		build(message)
	}
	var node OutgoingForwardNode
	if len(timestamp) == 0 {
		node = NewOutgoingForwardNode(senderUIN, senderName, message.Segments)
	} else {
		node = OutgoingForwardNode{
			SenderUIN: senderUIN, SenderName: senderName, Segments: message.Segments, Timestamp: timestamp[0],
		}
	}
	b.Nodes = append(b.Nodes, node)
}

func (b *OutgoingMessageBuilder) LightApp(jsonPayload string) *OutgoingMessageBuilder {
	return b.Add(OutgoingLightApp{JSONPayload: jsonPayload})
}

// LightAppJSON serializes an arbitrary JSON value without HTML escaping and
// appends it as a light-app segment. Unsupported Go values return an error and
// do not modify the builder.
func (b *OutgoingMessageBuilder) LightAppJSON(payload any) error {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(payload); err != nil {
		return err
	}
	encoded := bytes.TrimSuffix(buffer.Bytes(), []byte{'\n'})
	b.LightApp(string(encoded))
	return nil
}
