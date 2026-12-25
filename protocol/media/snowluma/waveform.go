package snowluma

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	proton "github.com/wzaidev/gooq/protocol/schemas/proton"
	"github.com/wzaidev/gooq/wire"
)

const (
	PTTWaveformBins    = 30
	PTTWaveformSilence = 25
)

// PCMWave is validated interleaved signed-16 little-endian RIFF PCM.
type PCMWave struct {
	PCM        []byte
	Channels   int
	SampleRate uint32
}

// PCMS16LEFromWAV parses RIFF chunks and rejects non-PCM/non-16-bit audio so a
// failed transcode cannot manufacture waveform bars. LIST/JUNK and odd-byte
// chunk padding are handled before the data chunk.
func PCMS16LEFromWAV(wav []byte) (PCMWave, error) {
	if len(wav) < 12 {
		return PCMWave{}, errors.New("snowluma media: wav is truncated")
	}
	if string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return PCMWave{}, errors.New("snowluma media: wav is not a RIFF/WAVE file")
	}
	var wave PCMWave
	var format, bits uint16
	haveData := false
	for offset := 12; offset+8 <= len(wav); {
		size := uint64(binary.LittleEndian.Uint32(wav[offset+4 : offset+8]))
		start := offset + 8
		end64 := uint64(start) + size
		if end64 > uint64(len(wav)) {
			return PCMWave{}, errors.New("snowluma media: wav chunk is truncated")
		}
		end := int(end64)
		switch string(wav[offset : offset+4]) {
		case "fmt ":
			if size < 16 {
				return PCMWave{}, errors.New("snowluma media: wav fmt chunk is short")
			}
			format = binary.LittleEndian.Uint16(wav[start : start+2])
			wave.Channels = int(binary.LittleEndian.Uint16(wav[start+2 : start+4]))
			wave.SampleRate = binary.LittleEndian.Uint32(wav[start+4 : start+8])
			bits = binary.LittleEndian.Uint16(wav[start+14 : start+16])
		case "data":
			wave.PCM = wav[start:end]
			haveData = true
		}
		next := end64 + size%2
		if next > uint64(len(wav)) {
			return PCMWave{}, errors.New("snowluma media: wav chunk padding is truncated")
		}
		offset = int(next)
	}
	if !haveData {
		return PCMWave{}, errors.New("snowluma media: wav has no data chunk")
	}
	if format != 1 {
		return PCMWave{}, fmt.Errorf("snowluma media: wav format %d is not PCM", format)
	}
	if wave.Channels < 1 {
		return PCMWave{}, errors.New("snowluma media: wav channel count is invalid")
	}
	if bits != 16 {
		return PCMWave{}, fmt.Errorf("snowluma media: wav bits %d is not s16", bits)
	}
	return wave, nil
}

type WaveformOptions struct {
	Channels int
	Bins     int
}

// AmplitudesFromPCMS16LE peaks each window across all channels. Quiet windows
// remain zero; only an empty or wholly silent clip receives the official 25
// floor on every bar.
func AmplitudesFromPCMS16LE(pcm []byte, options WaveformOptions) ([]byte, error) {
	channels, bins := options.Channels, options.Bins
	if channels == 0 {
		channels = 1
	}
	if bins == 0 {
		bins = PTTWaveformBins
	}
	if channels < 1 || bins < 1 {
		return nil, errors.New("snowluma media: waveform channels/bins must be >= 1")
	}
	frameSize := channels * 2
	frames := len(pcm) / frameSize
	if frames == 0 {
		return silentWaveform(bins), nil
	}
	out := make([]byte, bins)
	any := false
	for bin := 0; bin < bins; bin++ {
		start := bin * frames / bins
		end := (bin + 1) * frames / bins
		if end <= start {
			end = start + 1
		}
		peak := 0
		for frame := start; frame < end && frame < frames; frame++ {
			base := frame * frameSize
			for channel := 0; channel < channels; channel++ {
				sample := int(int16(binary.LittleEndian.Uint16(pcm[base+channel*2:])))
				if sample < 0 {
					sample = -sample
				}
				if sample > peak {
					peak = sample
				}
			}
		}
		amplitude := int(math.Min(255, math.Round(float64(peak*255)/32767)))
		if amplitude > 0 {
			any = true
		}
		out[bin] = byte(amplitude)
	}
	if !any {
		return silentWaveform(bins), nil
	}
	return out, nil
}

func silentWaveform(bins int) []byte {
	out := make([]byte, bins)
	for i := range out {
		out[i] = PTTWaveformSilence
	}
	return out
}

// EncodePTTWaveform uses the generated PttWaveform schema, not a hand-packed
// lookalike, so its output is accepted by the same codec as the rest of QQ media.
func EncodePTTWaveform(amplitudes []byte) ([]byte, error) {
	if len(amplitudes) == 0 {
		return nil, errors.New("snowluma media: ptt waveform amplitudes are empty")
	}
	return wire.Marshal(proton.ElementPttWaveformSchema, wire.Message{"size": uint32(len(amplitudes)), "amplitudes": amplitudes})
}

func DecodePTTWaveform(encoded []byte) (size uint32, amplitudes []byte, err error) {
	decoded, err := wire.Unmarshal(proton.ElementPttWaveformSchema, encoded)
	if err != nil {
		return 0, nil, err
	}
	size = uint32Field(decoded, "size")
	amplitudes = bytesField(decoded, "amplitudes")
	if uint64(size) != uint64(len(amplitudes)) {
		return 0, nil, fmt.Errorf("snowluma media: ptt waveform count %d != amplitudes %d", size, len(amplitudes))
	}
	return size, amplitudes, nil
}

// WaveformFromWAV performs the complete RIFF -> validated PCM -> 30 bars ->
// protobuf integration used by PTT upload preparation.
func WaveformFromWAV(wav []byte) ([]byte, error) {
	wave, err := PCMS16LEFromWAV(wav)
	if err != nil {
		return nil, err
	}
	amplitudes, err := AmplitudesFromPCMS16LE(wave.PCM, WaveformOptions{Channels: wave.Channels})
	if err != nil {
		return nil, err
	}
	return EncodePTTWaveform(amplitudes)
}

// MergePTTWaveform restores the computed waveform onto QQ's response so
// FinalizeMediaMsgInfo cannot drop it when the server omitted request-only PTT
// extensions. Existing reserves and unknown fields are preserved.
func MergePTTWaveform(upload wire.Message, waveform []byte) {
	if len(waveform) == 0 {
		return
	}
	msgInfo := messageField(upload, "msgInfo")
	if msgInfo == nil {
		return
	}
	ext := wire.Message{}
	for key, value := range messageField(msgInfo, "extBizInfo") {
		ext[key] = value
	}
	ptt := wire.Message{}
	for key, value := range messageField(ext, "ptt") {
		ptt[key] = value
	}
	ptt["waveform"] = append([]byte(nil), waveform...)
	ext["ptt"] = ptt
	msgInfo["extBizInfo"] = ext
}
