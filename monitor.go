package main

import (
	"bytes"
	"errors"
	"fmt"
	"syscall"
)

// udevGroup is the netlink multicast group udevd re-broadcasts events on once its rules
// have run, so /run/udev/data is already up to date when we hear about a device.
const udevGroup = 2

var watchedSubsystems = [][]byte{
	[]byte("SUBSYSTEM=usb"), []byte("SUBSYSTEM=input"), []byte("SUBSYSTEM=hid"),
	[]byte("SUBSYSTEM=bluetooth"), []byte("SUBSYSTEM=power_supply"),
}

// watchDevices signals on the returned channel whenever hardware may have changed.
// Bursts collapse into one pending signal. The channel closes if the socket fails.
func watchDevices() (<-chan struct{}, error) {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_KOBJECT_UEVENT)
	if err != nil {
		return nil, fmt.Errorf("opening udev socket: %w", err)
	}
	if err := syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: udevGroup}); err != nil {
		syscall.Close(fd)
		return nil, fmt.Errorf("listening for udev events: %w", err)
	}

	changed := make(chan struct{}, 1)
	go func() {
		defer close(changed)
		defer syscall.Close(fd)
		buf := make([]byte, 64*1024)
		for {
			n, _, err := syscall.Recvfrom(fd, buf, 0)
			switch {
			case errors.Is(err, syscall.EINTR):
				continue
			case errors.Is(err, syscall.ENOBUFS):
				// Events were dropped: assume one of them mattered.
			case err != nil:
				return
			case !isRelevant(buf[:n]):
				continue
			}
			select {
			case changed <- struct{}{}:
			default:
			}
		}
	}()
	return changed, nil
}

// isRelevant looks for a watched SUBSYSTEM among the message's NUL-separated properties.
func isRelevant(message []byte) bool {
	for field := range bytes.SplitSeq(message, []byte{0}) {
		for _, subsystem := range watchedSubsystems {
			// HasSuffix: the first property directly follows udev's binary header.
			if bytes.HasSuffix(field, subsystem) {
				return true
			}
		}
	}
	return false
}
