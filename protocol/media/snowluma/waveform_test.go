package snowluma

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"github.com/wzaidev/gooq/protocol/ext"
	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

func pcmBytes(samples ...int16) []byte {
	out := make([]byte, len(samples)*2)
	for i, sample := range samples {
		binary.LittleEndian.PutUint16(out[i*2:], uint16(sample))
	}
	return out
}

func testWAV(pcm []byte, channels, sampleRate uint16) []byte {
	var out bytes.Buffer
	out.WriteString("RIFF")
	_ = binary.Write(&out, binary.LittleEndian, uint32(36+len(pcm)))
	out.WriteString("WAVEfmt ")
	_ = binary.Write(&out, binary.LittleEndian, uint32(16))
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))
	_ = binary.Write(&out, binary.LittleEndian, channels)
	_ = binary.Write(&out, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(&out, binary.LittleEndian, uint32(sampleRate)*uint32(channels)*2)
	_ = binary.Write(&out, binary.LittleEndian, channels*2)
	_ = binary.Write(&out, binary.LittleEndian, uint16(16))
	out.WriteString("data")
	_ = binary.Write(&out, binary.LittleEndian, uint32(len(pcm)))
	out.Write(pcm)
	return out.Bytes()
}

func TestPCMS16LEFromWAVValidation(t *testing.T) {
	wav := testWAV(pcmBytes(0, 32767, -32768), 1, 16000)
	wave, err := PCMS16LEFromWAV(wav)
	if err != nil {
		t.Fatal(err)
	}
	if wave.Channels != 1 || wave.SampleRate != 16000 || !bytes.Equal(wave.PCM, pcmBytes(0, 32767, -32768)) {
		t.Fatalf("unexpected wave: %#v", wave)
	}
	nonPCM := append([]byte(nil), wav...)
	nonPCM[20] = 7
	if _, err := PCMS16LEFromWAV(nonPCM); err == nil {
		t.Fatal("accepted non-PCM WAV")
	}
	not16 := append([]byte(nil), wav...)
	binary.LittleEndian.PutUint16(not16[34:36], 8)
	if _, err := PCMS16LEFromWAV(not16); err == nil {
		t.Fatal("accepted non-s16 WAV")
	}
	if _, err := PCMS16LEFromWAV(wav[:20]); err == nil {
		t.Fatal("accepted truncated WAV")
	}
}

func TestPTTWaveformAmplitudesAndSilence(t *testing.T) {
	loud := make([]int16, 30)
	loud[0] = 32767
	amplitudes, err := AmplitudesFromPCMS16LE(pcmBytes(loud...), WaveformOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(amplitudes) != PTTWaveformBins || amplitudes[0] != 255 {
		t.Fatalf("amplitudes %v", amplitudes)
	}
	samples := make([]int16, 60)
	samples[0] = 32767
	amplitudes, _ = AmplitudesFromPCMS16LE(pcmBytes(samples...), WaveformOptions{Bins: 2})
	if !bytes.Equal(amplitudes, []byte{255, 0}) {
		t.Fatalf("quiet valley lost: %v", amplitudes)
	}
	amplitudes, _ = AmplitudesFromPCMS16LE(nil, WaveformOptions{Bins: 4})
	if !bytes.Equal(amplitudes, []byte{25, 25, 25, 25}) {
		t.Fatalf("silence floor %v", amplitudes)
	}
	stereo, _ := AmplitudesFromPCMS16LE(pcmBytes(0, 32767, 0, 0), WaveformOptions{Channels: 2, Bins: 1})
	if stereo[0] != 255 {
		t.Fatal("stereo second-channel peak was ignored")
	}
}

type staticWaveformDecoder struct {
	wav  []byte
	seen []byte
}

func (d *staticWaveformDecoder) DecodeWAV(_ context.Context, audio []byte) ([]byte, error) {
	d.seen = append([]byte(nil), audio...)
	return d.wav, nil
}

func TestPTTUploadWaveformCodecIntegrationAndPrivateFlags(t *testing.T) {
	audio := []byte("already-encoded-silk")
	samples := make([]int16, 60)
	samples[0] = 32767
	decoder := &staticWaveformDecoder{wav: testWAV(pcmBytes(samples...), 1, 24000)}
	compatibility, err := wire.Marshal(playbackCompatibilitySchema, wire.Message{"ptt": []byte{1, 2, 3}})
	if err != nil {
		t.Fatal(err)
	}
	var request ext.Ntv2UploadRequestParams
	service := PTTService{
		Pipeline: Pipeline{Requester: requesterFunc(func(_ context.Context, params ext.Ntv2UploadRequestParams) (wire.Message, error) {
			request = params
			return wire.Message{
				"msgInfo":    wire.Message{"msgInfoBody": []wire.Message{{"index": wire.Message{"fileUuid": "voice-id"}}}, "extBizInfo": wire.Message{}},
				"compatQMsg": compatibility,
			}, nil
		})},
		Decoder: decoder,
	}
	result, err := service.Upload(context.Background(), false, "recipient", PTTInput{Audio: audio, Duration: 3})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(decoder.seen, audio) {
		t.Fatal("waveform decoder did not receive the exact uploaded codec bytes")
	}
	pttRequest := messageField(request.ExtBizInfo, "ptt")
	if _, present := pttRequest["bytesGeneralFlags"]; present {
		t.Fatal("private bytesGeneralFlags must be omitted")
	}
	if len(bytesField(pttRequest, "waveform")) == 0 {
		t.Fatal("waveform was not attached to the actual upload request")
	}
	final, err := wire.Unmarshal(proton.HighwayEncodableMediaMsgInfoSchema, result.MsgInfo)
	if err != nil {
		t.Fatal(err)
	}
	waveform := bytesField(messageField(messageField(final, "extBizInfo"), "ptt"), "waveform")
	count, amplitudes, err := DecodePTTWaveform(waveform)
	if err != nil || count != PTTWaveformBins || len(amplitudes) != PTTWaveformBins || amplitudes[0] != 255 {
		t.Fatalf("finalized waveform invalid: count=%d amps=%v err=%v", count, amplitudes, err)
	}
	if result.FileID != "voice-id" || !bytes.Equal(result.CompatQMsg, compatibility) {
		t.Fatal("PTT upload metadata/playback bytes were not retained")
	}
	modern := []byte{0x0a, 0x01, 0x42}
	combined, err := AppendPrivateVoiceCompatibility(modern, result.CompatQMsg)
	if err != nil || !bytes.Equal(combined, append(append([]byte(nil), modern...), compatibility...)) {
		t.Fatalf("compatibility playback append failed: %v", err)
	}
	if _, err := AppendPrivateVoiceCompatibility(modern, []byte{0x08, 0x01}); err == nil {
		t.Fatal("incomplete playback compatibility was accepted")
	}
}

func TestPTTGroupGeneralFlags(t *testing.T) {
	prepared := &PreparedPTT{Hashes: MediaHashes{MD5: []byte{1}, SHA1: []byte{2}}, FileName: "a.amr"}
	params, _, err := BuildPTTUpload(prepared, true, 1)
	if err != nil {
		t.Fatal(err)
	}
	flags := bytesField(messageField(params.ExtBizInfo, "ptt"), "bytesGeneralFlags")
	want := []byte{0x9a, 0x01, 0x07, 0xaa, 0x03, 0x04, 0x08, 0x08, 0x12, 0x00}
	if !bytes.Equal(flags, want) {
		t.Fatalf("group flags %x", flags)
	}
}
