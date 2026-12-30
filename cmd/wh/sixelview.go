package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"wsl-hub/internal/files"
	"wsl-hub/internal/sixel"
)

// The full-screen sixel viewer owns the terminal between the TUI pausing
// (tea.ExecProcess) and resuming: it clears the text layer, paints a
// background-coloured rectangle over the graphics layer (so neither a
// previous session's image nor the resumed TUI shows stale pixels), draws
// the image fitted to the terminal, prints a chrome line, waits for any
// key, then repaints the graphics layer with the TUI background colour so
// the resumed wh paints cleanly over it.

// tuiBG is wh's background colour (#0b1016), used for the graphics-layer
// neutralisation passes.
var tuiBG = [3]uint8{0x0b, 0x10, 0x16}

func runSixelViewer(path string) error {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 {
		return fmt.Errorf("--sixel-view 需要终端输出（当前不是可用 tty）")
	}
	img, err := files.DecodeImage(path, files.MaxImageBytes)
	if err != nil {
		return fmt.Errorf("无法解码 %s：%v", filepath.Base(path), err)
	}
	bounds := img.Img.Bounds()
	cols, rows := int(ws.Col), int(ws.Row)
	// Reserve the bottom row for the chrome line when there is room.
	imageRows := rows
	if rows >= 4 {
		imageRows = rows - 1
	}
	fw, fh := sixel.Fit(bounds.Dx(), bounds.Dy(), cols, imageRows)
	if fw <= 0 || fh <= 0 {
		return fmt.Errorf("终端太小（%d×%d）", cols, rows)
	}
	stream := sixel.Encode(img.Img, fw, fh, sixel.DefaultMaxColors)
	if stream == nil {
		return fmt.Errorf("sixel 编码失败")
	}

	fd := int(os.Stdin.Fd())
	old, err := unix.IoctlGetTermios(fd, unix.TCGETS)
	if err != nil {
		return fmt.Errorf("标准输入不是终端：%v", err)
	}
	raw := *old
	raw.Iflag &^= unix.IGNBRK | unix.BRKINT | unix.PARMRK | unix.ISTRIP | unix.INLCR | unix.IGNCR | unix.ICRNL | unix.IXON
	raw.Oflag &^= unix.OPOST
	raw.Lflag &^= unix.ECHO | unix.ECHONL | unix.ICANON | unix.ISIG | unix.IEXTEN
	raw.Cc[unix.VMIN] = 1
	raw.Cc[unix.VTIME] = 0
	if err := unix.IoctlSetTermios(fd, unix.TCSETS, &raw); err != nil {
		return err
	}
	defer func() { _ = unix.IoctlSetTermios(fd, unix.TCSETS, old) }()

	var out strings.Builder
	out.WriteString("\x1b[2J\x1b[H")       // clear the text layer
	out.Write(solidRect(10*cols, 10*rows)) // neutralise the graphics layer
	out.WriteString("\x1b[H")              // sixel paints from the cursor
	out.Write(stream)                      // the image itself
	if rows >= 4 {
		fmt.Fprintf(&out, "\x1b[%d;1H\x1b[K %s · %d×%d · 按任意键返回", rows,
			filepath.Base(path), bounds.Dx(), bounds.Dy())
	}
	if _, err := os.Stdout.WriteString(out.String()); err != nil {
		return err
	}

	// Any key (arrows, Esc, letters…) returns to the file list.
	one := make([]byte, 1)
	_, _ = os.Stdin.Read(one)

	// Repaint the image rectangle with the TUI background colour so the
	// resumed wh does not show leftover graphics.
	out.Reset()
	out.WriteString("\x1b[1;1H")
	out.Write(solidRect(fw, fh))
	_, _ = os.Stdout.WriteString(out.String())
	return nil
}

// solidRect returns a sixel DCS painting a w-column × h-data-row rectangle
// with a single colour (here: wh's background), covering the graphics layer.
func solidRect(w, h int) []byte {
	if w <= 0 || h <= 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("\x1bP0;1;0q")
	fmt.Fprintf(&b, "#1;2;%d;%d;%d", pct(tuiBG[0]), pct(tuiBG[1]), pct(tuiBG[2]))
	for band := 0; band*6 < h; band++ {
		n := 6
		if h-band*6 < 6 {
			n = h - band*6
		}
		if band > 0 {
			b.WriteByte('-')
		}
		fmt.Fprintf(&b, "!%d%c", w, rune(0x3F+((1<<n)-1)))
	}
	b.WriteString("\x1b\\")
	return []byte(b.String())
}

func pct(v uint8) int {
	return (int(v)*100 + 127) / 255
}
