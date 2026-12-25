// Package flash implements QQ FlashTransfer (fileset) using only SSO/OIDB and
// HTTPS protocol calls. It includes fileset creation, two-pass 1 MiB slice
// uploads, thumbnails, sharing, download resolution and fileset management.
//
// Client uses protocol/service.Dispatcher for authenticated OIDB calls and a
// separate net/http client for sliceupload and download HTTP traffic. No QQ
// process, injected session, Highway connection or placeholder response is
// involved.
package flash
