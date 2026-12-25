// Package snowpush decodes SnowLuma's QQ NT push, history and client-receipt
// protocol surface without changing Acidify's existing event model.
//
// The package deliberately keeps dataline decoding, blank-message policy,
// system-push deduplication, invitation tracking and transport behind small
// interfaces. Generated Proton schemas in protocol/schemas/proton are the only
// wire definitions used by the implementation.
package snowpush
