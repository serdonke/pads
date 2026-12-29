package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"reflect"
	"strings"
	"time"

	"fyne.io/systray"
)

// gamepadPNG is Breeze Dark's input-gamepad icon (KDE, LGPL).
//
//go:embed gamepad.png
var gamepadPNG []byte

// settleTime: replugging a pad fires a burst of events; wait for them to stop.
const settleTime = 400 * time.Millisecond

type state int

const (
	stateNone state = iota
	stateOK
	stateWarn
)

var stateColors = map[state]color.NRGBA{
	stateNone: {0x7f, 0x8c, 0x8d, 0xff},
	stateOK:   {0x2e, 0xcc, 0x71, 0xff},
	stateWarn: {0xf3, 0x9c, 0x12, 0xff},
}

// overallState picks the tray icon's colour.
//
// TODO: decide the rule. Currently = worst real pad wins, impostors ignored
// (an always-plugged-in keyboard can be one, which would keep the icon amber forever).
// Alternatives: amber only if *no* pad is OK; amber when an impostor is present *and* there
// are real pads too (a game might take it as player 1); ignore pads without rumble.
func overallState(devices []Device) state {
	pads, _ := split(devices)
	if len(pads) == 0 {
		return stateNone
	}
	for _, p := range pads {
		if !p.OK {
			return stateWarn
		}
	}
	return stateOK
}

func runTray() error {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		return errors.New("no D-Bus session (DBUS_SESSION_BUS_ADDRESS is unset)")
	}
	icons, err := makeIcons()
	if err != nil {
		return err
	}
	changed, err := watchDevices()
	if err != nil {
		return err
	}

	var failure error
	systray.Run(func() {
		systray.SetTitle("Controllers")
		t := &tray{icons: icons}
		t.show(scan())
		go func() {
			failure = t.loop(changed)
			systray.Quit()
		}()
	}, nil)
	return failure
}

type tray struct {
	icons         map[state][]byte
	devices       []Device
	recheck, quit *systray.MenuItem
}

func (t *tray) loop(changed <-chan struct{}) error {
	var settled <-chan time.Time
	for {
		select {
		case _, open := <-changed:
			if !open {
				return errors.New("lost the udev event socket")
			}
			settled = time.After(settleTime)
		case <-settled:
			settled = nil
			t.refresh()
		case <-t.recheck.ClickedCh:
			t.refresh()
		case <-t.quit.ClickedCh:
			return nil
		}
	}
}

// refresh redraws only on a real change, so unrelated events don't disturb an open menu.
func (t *tray) refresh() {
	if devices := scan(); !reflect.DeepEqual(devices, t.devices) {
		t.show(devices)
	}
}

func (t *tray) show(devices []Device) {
	t.devices = devices
	pads, impostors := split(devices)
	var tips []string

	systray.SetIcon(t.icons[overallState(devices)])
	systray.ResetMenu()
	if len(pads) == 0 {
		addLabel("No controllers connected")
		tips = append(tips, "No controllers connected")
	}
	for _, p := range pads {
		mark := "🟢"
		if !p.OK {
			mark = "🟠"
		}
		lines := []string{
			fmt.Sprintf("%s via %s", p.Style, p.Driver),
			fmt.Sprintf("rumble %s, %s%s", yesNo(p.Rumble), p.Bus, batteryText(p, ", battery ")),
			fmt.Sprintf("id %s  (%s)", p.ID, p.Node),
		}
		if p.Hint != "" {
			lines = append(lines, "→ "+p.Hint)
		}
		addSubmenu(mark+" "+p.Name, lines)
		tips = append(tips, fmt.Sprintf("%s %s: %s, rumble %s", mark, p.Name, p.Style, yesNo(p.Rumble)))
	}
	if len(impostors) > 0 {
		systray.AddSeparator()
		addLabel("Posing as controllers:")
	}
	for _, d := range impostors {
		addSubmenu("🎭 "+d.Name, []string{
			"really a " + d.Really,
			d.Why,
			fmt.Sprintf("id %s  (%s)", d.ID, d.Node),
			"games/Steam may take it as a controller",
		})
		tips = append(tips, fmt.Sprintf("🎭 %s: %s posing as a controller", d.Name, d.Really))
	}
	systray.AddSeparator()
	t.recheck = systray.AddMenuItem("Re-check now", "")
	t.quit = systray.AddMenuItem("Quit", "")
	systray.SetTooltip(strings.Join(tips, "\n"))
}

func addLabel(text string) {
	systray.AddMenuItem(menuText(text), "").Disable()
}

func addSubmenu(title string, lines []string) {
	menu := systray.AddMenuItem(menuText(title), "")
	for _, line := range lines {
		menu.AddSubMenuItem(menuText(line), "").Disable()
	}
}

// menuText escapes underscores, which D-Bus menus treat as keyboard-shortcut markers.
func menuText(s string) string { return strings.ReplaceAll(s, "_", "__") }

// makeIcons draws the gamepad with a status dot in its bottom-right corner, per state.
func makeIcons() (map[state][]byte, error) {
	base, err := png.Decode(bytes.NewReader(gamepadPNG))
	if err != nil {
		return nil, fmt.Errorf("decoding embedded icon: %w", err)
	}
	icons := map[state][]byte{}
	for s, dotColor := range stateColors {
		size := base.Bounds().Dx()
		img := image.NewRGBA(base.Bounds())
		draw.Draw(img, img.Bounds(), base, base.Bounds().Min, draw.Src)
		radius := float64(size) / 5
		center := float64(size) - radius - 2
		fillCircle(img, center, radius+2, color.NRGBA{0, 0, 0, 0xa0})
		fillCircle(img, center, radius, dotColor)
		var out bytes.Buffer
		if err := png.Encode(&out, img); err != nil {
			return nil, fmt.Errorf("encoding icon: %w", err)
		}
		icons[s] = out.Bytes()
	}
	return icons, nil
}

// fillCircle draws an antialiased disc centred on (center, center).
func fillCircle(img draw.Image, center, radius float64, c color.NRGBA) {
	draw.DrawMask(img, img.Bounds(), image.NewUniform(c), image.Point{}, disc{center, radius, img.Bounds()}, img.Bounds().Min, draw.Over)
}

type disc struct {
	center, radius float64
	bounds         image.Rectangle
}

func (d disc) ColorModel() color.Model { return color.AlphaModel }
func (d disc) Bounds() image.Rectangle { return d.bounds }
func (d disc) At(x, y int) color.Color {
	const n = 4 // n×n samples per pixel
	hits := 0
	for i := range n * n {
		dx := float64(x) + (float64(i%n)+0.5)/n - d.center
		dy := float64(y) + (float64(i/n)+0.5)/n - d.center
		if dx*dx+dy*dy <= d.radius*d.radius {
			hits++
		}
	}
	return color.Alpha{uint8(hits * 255 / (n * n))}
}
