//go:build !linux

package main

import "errors"
import "context"

func listenEthernet(context.Context, string, []Device, func([]byte)) error {
	return errors.New("L2 monitoring requires Linux")
}
