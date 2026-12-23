// Package desktop implements the native macOS chat interface and application
// state for 飞简.
//
// Architectural boundaries:
//   - No credentials, cookies, endpoints, or HTTP auth headers live here; the
//     host shell (cmd/finch) owns account storage and passes a pre-authorized
//     Service into NewConnected / NewReconnectingSession.
//   - All App state is owned exclusively by the UI thread. Background goroutines
//     launched through connection.job or taskSlot return closures that are
//     drained and applied on the UI thread via App.drainLive.
//   - Dual mode: OpenLocal runs against synthetic local playback data for
//     offline development and UI verification; NewReconnectingSession runs
//     against live Feishu IM + WebSocket push.
//   - Memory hygiene: decoded bitmaps (thumbnails, avatars, sticker previews,
//     custom emoji badges, and the emoji sprite sheet) are bounded and
//     released via App.TrimImages when the window hides or macOS signals
//     memory pressure.
package desktop
