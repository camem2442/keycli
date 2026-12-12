//go:build linux

package githubissuer

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPrivateSocketOnlyAcceptsBoundPeerAndRequest(t *testing.T) {
	for _, tc := range []struct {
		name, request string
		uid           uint32
		want          bool
	}{
		{"wrong peer", exactLeaseRequest(11, 22, testScope) + "\n", uint32(os.Geteuid()) + 1, false},
		{"wrong scope", exactLeaseRequest(11, 23, testScope) + "\n", uint32(os.Geteuid()), false},
		{"wrong request", "arbitrary-signing-request\n", uint32(os.Geteuid()), false},
		{"exact request", exactLeaseRequest(11, 22, testScope) + "\n", uint32(os.Geteuid()), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "ki")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			path := filepath.Join(dir, "s")
			issuer := &fixtureAPI{now: time.Now}
			b := &Broker{api: issuer, journal: &memoryJournal{}, now: issuer.now}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				done <- serveSocket(ctx, serviceConfig{Socket: path, SocketGID: uint32(os.Getegid()), CallerUID: tc.uid, Scope: testScope, AppID: 11, InstallationID: 22}, b)
			}()
			deadline := time.Now().Add(2 * time.Second)
			for {
				info, err := os.Lstat(path)
				if err == nil && info.Mode().Perm() == 0660 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("socket did not start")
				}
				time.Sleep(time.Millisecond)
			}
			c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(2 * time.Second))
			if !peerUID(c, uint32(os.Geteuid())) || peerUID(c, uint32(os.Geteuid())+1) {
				t.Fatal("kernel peer identity check failed")
			}
			_, _ = io.WriteString(c, tc.request)
			_ = c.CloseWrite()
			var result wireLease
			if err := readJSON(c, 16384, &result); tc.want != (err == nil && result.Status == "ok" && result.Token == "fixture") {
				t.Fatalf("unexpected socket outcome: %v", err)
			}
			cancel()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			_, err = os.Lstat(path)
			if !errors.Is(err, os.ErrNotExist) {
				t.Fatal("foreground socket remained")
			}
		})
	}
}

func TestDurablePendingJournal(t *testing.T) {
	dir := t.TempDir()
	first := fileJournal{dir: dir}
	if first.check() != nil || first.begin() != nil {
		t.Fatal("could not claim fresh issuance")
	}
	reopened := fileJournal{dir: dir}
	if !errors.Is(reopened.check(), ErrHold) || !errors.Is(reopened.begin(), ErrHold) {
		t.Fatal("unsettled issuance did not block a new one")
	}
	if first.complete() != nil || reopened.check() != nil {
		t.Fatal("settled issuance still held")
	}
}

func TestChangedRegistrationStaysRevokedUntilRestart(t *testing.T) {
	for _, name := range []string{"removed", "replacement"} {
		t.Run(name, func(t *testing.T) {
			pinned := serviceConfig{AppID: 11, InstallationID: 22, Scope: testScope}
			current, loadErr := pinned, error(nil)
			active := registrationActive(pinned, func() (serviceConfig, error) { return current, loadErr })
			if !active() {
				t.Fatal("initial pin rejected")
			}
			if name == "removed" {
				loadErr = os.ErrNotExist
			} else {
				current.Scope.RepositoryID++
			}
			if active() {
				t.Fatal("withdrawn registration accepted")
			}
			current, loadErr = pinned, nil
			if active() {
				t.Fatal("restoring the file revived the running process")
			}
		})
	}
}

func TestLeaseRequestRejectsScopeReplacementAndUnboundMint(t *testing.T) {
	cfg := serviceConfig{AppID: 11, InstallationID: 22, Scope: testScope}
	changed := testScope
	changed.RepositoryID++
	for _, request := range []string{
		exactLeaseRequest(11, 22, changed),
		"lease-v3 " + testScope.Repository + " 0",
		reuseRequest + "example-owner/other 00112233445566778899aabbccddeeff",
		boundReuseRequest + bindingRequestSuffix(11, 22, changed) + " 00112233445566778899aabbccddeeff",
	} {
		if _, err := parseLeaseRequest(request, cfg); !errors.Is(err, ErrRejected) {
			t.Fatal("incorrect binding accepted")
		}
	}
	id := "00112233445566778899aabbccddeeff"
	if got, err := parseLeaseRequest(boundReuseRequest+bindingRequestSuffix(11, 22, testScope)+" "+id, cfg); err != nil || got != id {
		t.Fatal("bound reuse rejected")
	}
}
