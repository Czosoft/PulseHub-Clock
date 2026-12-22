//go:build !linux

package main

import "errors"

func listenEthernet(string, []Device, func([]byte)) error {
	return errors.New("L2 monitoring requires Linux")
}
