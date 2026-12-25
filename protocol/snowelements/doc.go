// Package snowelements implements SnowLuma's closed message-element contract and
// outbound QQ wire builders without changing Acidify's ordinary message sends.
//
// Elements are JSON-shaped maps so runtime callers retain the same excess-field,
// required-field, and numeric checks as the TypeScript implementation. Builders
// use the generated Proton schemas. Media I/O, identity lookups, face-catalog
// lookups, and uploaded-file metadata are injected through SendContext; no QQ
// process or Hook facilities are used.
//
// Legacy CustomFace/NotOnlineImage compatibility elements are emitted only when
// SendContext.ForwardFake is true. They are storage compatibility for long
// messages, never an alteration of ordinary Acidify image sends.
package snowelements
