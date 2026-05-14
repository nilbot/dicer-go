package client

import (
	"fmt"
	"net"
)

// listenerSocket is a small wrapper so tests can substitute it.
func listenerSocket(port int) (net.Listener, error) {
	return net.Listen("tcp", fmt.Sprintf(":%d", port))
}
