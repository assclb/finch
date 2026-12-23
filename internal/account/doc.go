// Package account owns Feishu/Lark authentication, credential persistence,
// region-scoped HTTP cookie isolation, IM gateway requests, and WebSocket
// push dialing.
//
// Security boundaries:
//   - Session cookies are attached exclusively to the authenticated account's
//     region domains (feishu.cn / larksuite.com) and never sent to third-party
//     hosts or image CDNs.
//   - Credentials are stored in user-only (0600) local files and never passed
//     into internal/desktop.
package account
