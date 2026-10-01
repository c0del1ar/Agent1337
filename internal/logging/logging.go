// Package logging menyiapkan logger aplikasi (log/slog) dengan output
// ke stderr dan file logs/app.log di dalam workspace.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

const maxLogSize = 10 << 20 // 10 MB — dipotong saat startup berikutnya

// Setup membuat logger aplikasi. Fungsi kedua yang dikembalikan harus
// dipanggil saat shutdown untuk menutup file log.
func Setup(workspace string, debug bool) (*slog.Logger, func(), error) {
	dir := filepath.Join(workspace, "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, fmt.Errorf("logging: create dir: %w", err)
	}
	path := filepath.Join(dir, "app.log")
	if info, err := os.Stat(path); err == nil && info.Size() > maxLogSize {
		// Putar: log lama disimpan satu generasi, log baru mulai kosong.
		_ = os.Rename(path, path+".old")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, nil, fmt.Errorf("logging: open %s: %w", path, err)
	}
	level := slog.LevelInfo
	if debug {
		level = slog.LevelDebug
	}
	handler := slog.NewTextHandler(io.MultiWriter(os.Stderr, f), &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				a.Value = slog.StringValue(a.Value.Time().UTC().Format("2006-01-02T15:04:05.000Z"))
			}
			return a
		},
	})
	close := func() { f.Close() }
	return slog.New(handler), close, nil
}
