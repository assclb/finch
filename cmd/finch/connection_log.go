package main

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"finch/internal/desktop"
)

const maxConnectionLog = 128 << 10

// Invoked on the window thread once per finished list request. Keep at most
// one previous segment. No raw errors, URLs or message data enter this file.
func (s *shell) logInbox(report desktop.InboxReport) error {
	return s.appendConnectionLog(fmt.Sprintf("inbox %s", report))
}

func (s *shell) appendConnectionLog(entry string) error {
	path := filepath.Join(s.root, "connection.log")
	line := fmt.Sprintf("%s %s\n", time.Now().Format(time.RFC3339), entry)
	info, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if info != nil && info.Size()+int64(len(line)) > maxConnectionLog {
		if err := os.Rename(path, path+".1"); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(line)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
