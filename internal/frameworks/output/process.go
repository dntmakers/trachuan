package output

import (
	"io"
	"log/slog"
	"os"
)

func ProcessStreams() (io.Writer, io.Writer) { return os.Stdout, os.Stderr }

func (g *Gate) InstallLogger() func() {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(g.Stderr(), nil)))
	return func() { slog.SetDefault(previous) }
}
