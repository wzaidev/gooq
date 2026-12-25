// Package snowluma implements SnowLuma's protocol-only rich-media behavior.
//
// It owns source loading, crash-safe staging, image/video/PTT request
// construction, hashing and waveform codecs. Network OIDB calls and
// ACK-validating Highway transport are injected through small interfaces; this
// package never turns a missing transport or an unacknowledged upload into a
// successful result.
// Audio passed to PTTService.Prepare must already be encoded for QQ (normally
// SILK). PTTService.PrepareFile additionally supports real file-based probing
// and conversion through an injectable addon; ExecFFmpegAddon uses external
// ffmpeg/ffprobe and honestly requires NT SILK support for encoding. A
// WaveformDecoder can supply a real SILK-to-RIFF decoder for upload peaks.
package snowluma
