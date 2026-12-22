package hostbridge

import "net"

// UnixPeerUID authenticates the connected Unix stream peer against the pinned
// host UID. Platform implementations use kernel peer credentials; unsupported
// platforms always return false.
func UnixPeerUID(conn *net.UnixConn, expected uint32) bool {
	return authorityPeerUID(conn, expected)
}
