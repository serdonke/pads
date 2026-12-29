// Command pads lists connected game controllers: driver, input style, rumble, bus, battery.
// It also lists "impostors": keyboards, mice etc. that the system tags as a joystick
// (games/Steam/SDL may grab them as a controller).
package main

import (
	"encoding/json"
	"fmt"
	"os"
)

const usage = `usage:
  pads          human-readable list
  pads --json   machine-readable list
  pads tray     system tray icon, updates live

exit status of the lists (real pads only): 0 all OK, 1 some limited, 2 none connected
`

func main() {
	mode := ""
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	switch mode {
	case "":
		devices := scan()
		printDevices(devices)
		os.Exit(exitCode(devices))
	case "--json":
		devices := scan()
		if err := json.NewEncoder(os.Stdout).Encode(devices); err != nil {
			fmt.Fprintln(os.Stderr, "pads:", err)
			os.Exit(3)
		}
		os.Exit(exitCode(devices))
	case "tray":
		if err := runTray(); err != nil {
			fmt.Fprintln(os.Stderr, "pads tray:", err)
			os.Exit(3)
		}
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(64)
	}
}

func exitCode(devices []Device) int {
	pads, _ := split(devices)
	if len(pads) == 0 {
		return 2
	}
	for _, p := range pads {
		if !p.OK {
			return 1
		}
	}
	return 0
}

func printDevices(devices []Device) {
	pads, impostors := split(devices)
	if len(pads) == 0 {
		fmt.Println("no controllers connected")
	}
	for _, p := range pads {
		mark := "OK  "
		if !p.OK {
			mark = "WARN"
		}
		fmt.Printf("[%s] %s  (%s, %s)\n", mark, p.Name, p.ID, p.Bus)
		fmt.Printf("       %s via %s, rumble %s%s\n", p.Style, p.Driver, yesNo(p.Rumble), batteryText(p, "  battery "))
		if p.Hint != "" {
			fmt.Printf("       -> %s\n", p.Hint)
		}
	}
	for _, d := range impostors {
		fmt.Printf("[LARP] %s  (%s)\n", d.Name, d.ID)
		fmt.Printf("       a %s posing as a controller: %s\n", d.Really, d.Why)
	}
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "NO"
}

func batteryText(d Device, prefix string) string {
	if d.Battery == nil {
		return ""
	}
	return fmt.Sprintf("%s%d%%", prefix, *d.Battery)
}
