// Package protocol implements the Feishu/Lark IM binary protocol used by 飞简.
//
// Layering:
//   - Transport agnostic: Client accepts an Exchange function for gateway RPC
//     packets and parses WebSocket push frames without owning cookies, login
//     state, or host URLs.
//   - MediaClient wraps Client with a restricted HTTP client for encrypted
//     attachment upload/download and custom emoji resources.
//   - Core message and feed schemas live under internal/im/protocol/pb; incremental
//     or sparse protocol extensions decode safely via wire.go helpers with
//     unknown-field tolerance so server additions never break old clients.
package protocol
