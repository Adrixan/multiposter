//go:build tools

// Dependencies the telegram and whatsapp packages are built on; kept in go.mod until the implementations
// import them.
package gocore

import (
	_ "github.com/gotd/td/telegram"
	_ "go.mau.fi/whatsmeow"
	_ "modernc.org/sqlite"
)
