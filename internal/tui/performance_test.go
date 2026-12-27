package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"github.com/venabots/autoreview/internal/engine"
)

func BenchmarkBusyView(b *testing.B) {
	for _, count := range []int{4, newestListed} {
		for _, event := range []string{"spinner", "clock", "log-spinner"} {
			b.Run(fmt.Sprintf("%d/%s", count, event), func(b *testing.B) {
				s := snapshot()
				for len(s.Reviews) < count {
					row := s.Reviews[0]
					row.PR.Number = 10 + len(s.Reviews)
					s.Reviews = append(s.Reviews, row)
				}
				s.Jobs = []engine.Job{{PR: 9, State: engine.JobRunning, StartedAt: start}}
				s.RunDir = b.TempDir()
				m := New(&fakeEngine{snap: s}, Actions{})
				m.now = start
				m = send(m, tea.WindowSizeMsg{Width: 150, Height: 30})
				if event == "log-spinner" {
					writeRunLog(b, logPath(s), logKeep)
					m = send(m, keys["l"])
				}
				b.ReportAllocs()
				for b.Loop() {
					if event == "clock" {
						m = send(m, tickMsg(m.now.Add(time.Second)))
					} else {
						m = send(m, spinner.TickMsg{})
					}
					_ = m.View()
				}
			})
		}
	}
}

func BenchmarkLoadLogTail(b *testing.B) {
	for _, size := range []int{logKeep, 8 << 20} {
		b.Run(fmt.Sprintf("%dKiB", size>>10), func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "autoreview.log")
			writeRunLog(b, path, size)
			b.ReportAllocs()
			for b.Loop() {
				_ = logTail{}.loaded(path)
			}
		})
	}
}

func writeRunLog(b *testing.B, path string, size int) {
	b.Helper()
	const entry = "start   #9 @alice (reviewing)\n"
	if err := os.WriteFile(path, []byte(strings.Repeat(entry, size/len(entry)+1)[:size]), 0o600); err != nil {
		b.Fatal(err)
	}
}
