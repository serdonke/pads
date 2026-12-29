package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type Kind string

const (
	KindPad      Kind = "pad"
	KindImpostor Kind = "impostor"
)

type Device struct {
	Kind   Kind   `json:"kind"`
	Name   string `json:"name"`
	ID     string `json:"id"` // vendor:product
	Node   string `json:"node"`
	Driver string `json:"driver"`
	OK     bool   `json:"ok"`

	// Real pads only.
	Style   string `json:"style,omitempty"`
	Rumble  bool   `json:"rumble"`
	Bus     string `json:"bus,omitempty"`
	Battery *int   `json:"battery"` // percent, nil if unknown
	Hint    string `json:"hint,omitempty"`

	// Impostors only.
	Really string `json:"really,omitempty"` // what it actually is
	Why    string `json:"why,omitempty"`    // why it got tagged as a joystick
}

const (
	steamVirtualPad = "28de:11ff" // Steam Input's virtual Xbox pads: not real hardware
	powerABattle    = "20d6:402b" // same ID in both modes; the USB serial says which
)

// styles maps a kernel driver (without any "hid-" prefix) to the name shown to the user.
var styles = map[string]string{
	"xpad":        "XInput",
	"xpadneo":     "XInput",
	"microsoft":   "XInput",
	"playstation": "PlayStation",
	"sony":        "PlayStation",
	"nintendo":    "Nintendo",
	"steam":       "Steam",
	"generic":     "DInput/generic HID",
}

// Kernel input event codes (linux/input-event-codes.h).
const (
	btnTrigger = 0x120
	btnSouth   = 0x130
)

var axisNames = map[int]string{
	0: "X", 1: "Y", 2: "Z", 3: "RX", 4: "RY", 5: "RZ", 16: "HAT0X", 17: "HAT0Y", 40: "MISC",
}

// scan lists every input device udev tags as a joystick, ordered by event number.
func scan() []Device {
	devices := []Device{}
	for _, ev := range eventDevices() {
		if ev.tags["ID_INPUT_JOYSTICK"] != "1" {
			continue
		}
		if d := describe(ev); d.ID != steamVirtualPad {
			devices = append(devices, d)
		}
	}
	return devices
}

func split(devices []Device) (pads, impostors []Device) {
	for _, d := range devices {
		if d.Kind == KindPad {
			pads = append(pads, d)
		} else {
			impostors = append(impostors, d)
		}
	}
	return pads, impostors
}

func describe(ev eventDevice) Device {
	input := filepath.Dir(ev.path) // .../inputN/eventM -> .../inputN
	usb := findAncestor(ev.path, func(dir string) bool { return exists(dir, "idVendor") })
	axes := parseBitmap(read(input, "capabilities/abs"))
	keys := parseBitmap(read(input, "capabilities/key"))

	d := Device{
		Name:   read(input, "name"),
		ID:     strings.ToLower(read(input, "id/vendor") + ":" + read(input, "id/product")),
		Node:   "/dev/input/" + filepath.Base(ev.path),
		Driver: driverOf(ev.path),
	}

	// udev also tags e.g. keyboard "System Control" interfaces as joysticks;
	// a real pad has gamepad/joystick buttons and at least two axes.
	hasButtons := slices.Contains(keys, btnSouth) || slices.Contains(keys, btnTrigger)
	if !hasButtons || len(axes) < 2 {
		d.Kind = KindImpostor
		d.OK = true
		d.Really = reallyIs(ev, usb)
		d.Why = whyJoystick(axes, hasButtons)
		return d
	}

	shortDriver := strings.TrimPrefix(d.Driver, "hid-")
	dedicated := shortDriver != "generic"
	d.Kind = KindPad
	d.Style = d.Driver
	if style, known := styles[shortDriver]; known {
		d.Style = style
	}
	d.Rumble = len(parseBitmap(read(input, "capabilities/ff"))) > 0
	d.OK = dedicated && d.Rumble
	d.Battery = batteryOf(ev.path)
	switch read(input, "id/bustype") {
	case "0003":
		d.Bus = "usb"
	case "0005":
		d.Bus = "bluetooth"
	default:
		d.Bus = "other"
	}
	switch {
	case d.ID == powerABattle && usb != "" && strings.Contains(strings.ToLower(read(usb, "serial")), "dinput"):
		d.Hint = "PowerA in DInput: hold SELECT+START 3s"
	case !dedicated:
		d.Hint = "generic driver: may lack rumble/mapping; try the pad's XInput mode"
	case !d.Rumble:
		d.Hint = "no rumble exposed"
	}
	return d
}

// reallyIs says what an impostor actually is, judged by its own udev tags and those of
// the other interfaces on the same USB device.
func reallyIs(ev eventDevice, usb string) string {
	related := []eventDevice{ev}
	if usb != "" {
		for _, other := range eventDevices() {
			if strings.HasPrefix(other.path, usb+"/") {
				related = append(related, other)
			}
		}
	}
	for _, kind := range []struct{ tag, label string }{
		{"ID_INPUT_KEYBOARD", "keyboard"},
		{"ID_INPUT_TABLET", "drawing tablet"},
		{"ID_INPUT_MOUSE", "mouse"},
		{"ID_INPUT_TOUCHPAD", "touchpad"},
		{"ID_INPUT_ACCELEROMETER", "motion sensor"},
		{"ID_INPUT_KEY", "button/key device"},
	} {
		for _, dev := range related {
			if dev.tags[kind.tag] == "1" {
				return kind.label
			}
		}
	}
	return "input device"
}

func whyJoystick(axes []int, hasButtons bool) string {
	var names []string
	for _, axis := range axes {
		name, known := axisNames[axis]
		if !known {
			name = strconv.Itoa(axis)
		}
		names = append(names, name)
	}
	if len(names) == 0 {
		names = []string{"none"}
	}
	why := "axes " + strings.Join(names, ", ")
	if !hasButtons {
		why += " but no gamepad buttons"
	}
	return why
}

// --- sysfs / udev database -------------------------------------------------

type eventDevice struct {
	path string            // resolved sysfs path, .../inputN/eventM
	tags map[string]string // udev properties
}

func eventDevices() []eventDevice {
	links, _ := filepath.Glob("/sys/class/input/event*")
	number := func(path string) int {
		n, _ := strconv.Atoi(strings.TrimPrefix(filepath.Base(path), "event"))
		return n
	}
	slices.SortFunc(links, func(a, b string) int { return number(a) - number(b) })

	var devices []eventDevice
	for _, link := range links {
		path, err := filepath.EvalSymlinks(link)
		if err != nil {
			continue // unplugged while we were looking
		}
		db, _ := os.ReadFile("/run/udev/data/c" + read(path, "dev"))
		devices = append(devices, eventDevice{path, parseUdevTags(string(db))})
	}
	return devices
}

// parseUdevTags reads the "E:KEY=value" lines of a /run/udev/data file.
func parseUdevTags(db string) map[string]string {
	tags := map[string]string{}
	for line := range strings.Lines(db) {
		if property, ok := strings.CutPrefix(strings.TrimSpace(line), "E:"); ok {
			key, value, _ := strings.Cut(property, "=")
			tags[key] = value
		}
	}
	return tags
}

// parseBitmap returns the set bits of a sysfs capability bitmap, lowest first.
// The format is space-separated 64-bit hex words, most significant word first.
func parseBitmap(bitmap string) []int {
	var bits []int
	words := strings.Fields(bitmap)
	slices.Reverse(words)
	for i, word := range words {
		value, err := strconv.ParseUint(word, 16, 64)
		if err != nil {
			return nil
		}
		for bit := range 64 {
			if value>>bit&1 == 1 {
				bits = append(bits, i*64+bit)
			}
		}
	}
	return bits
}

// findAncestor walks up from path and returns the first directory that matches, or "".
func findAncestor(path string, matches func(dir string) bool) string {
	for dir := path; strings.HasPrefix(dir, "/sys/devices/"); dir = filepath.Dir(dir) {
		if matches(dir) {
			return dir
		}
	}
	return ""
}

func driverOf(path string) string {
	dir := findAncestor(path, func(dir string) bool { return linkName(dir, "driver") != "" })
	if dir == "" {
		return "?"
	}
	return linkName(dir, "driver")
}

// batteryOf finds the charge level; power_supply nodes hang off the HID device.
func batteryOf(path string) *int {
	hid := findAncestor(path, func(dir string) bool { return linkName(dir, "subsystem") == "hid" })
	if hid == "" {
		return nil
	}
	supplies, _ := filepath.Glob(fmt.Sprintf("%s/power_supply/*", hid))
	for _, supply := range supplies {
		if percent, err := strconv.Atoi(read(supply, "capacity")); err == nil {
			return &percent
		}
	}
	return nil
}

func read(dir, name string) string {
	data, _ := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimSpace(string(data))
}

func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

func linkName(dir, name string) string {
	target, err := os.Readlink(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return filepath.Base(target)
}
