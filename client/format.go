package client

import (
	"fmt"
	"strings"

	"github.com/nottherealsanta/inverse-meat-proxy/board"
)

func FormatMessage(m board.Message) string {
	return fmt.Sprintf("#%d [%s] %s (%s): %s", m.ID, m.Channel, m.From, m.TS, m.Text)
}

func FormatMessages(msgs []board.Message) string {
	var b strings.Builder
	for i, m := range msgs {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(FormatMessage(m))
	}
	return b.String()
}

func FormatInfo(info board.Info) string {
	last := fmt.Sprintf("%d", info.LastID)
	if info.LastID == 0 {
		last = "none"
	}
	return fmt.Sprintf("Board: %s\nMessages: %d (last id: %s)\nChannels: %s",
		info.Name, info.Count, last, strings.Join(info.Channels, ", "))
}
