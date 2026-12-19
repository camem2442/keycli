package cloudflare

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type workerVersionWriteFixture struct {
	upload     WorkerVersionUploadRequest
	deploy     WorkerVersionDeployRequest
	argvPath   string
	configPath string
	pin        string
	guardCalls int
}

func testWorkerVersionWrite(t *testing.T, body string) workerVersionWriteFixture {
	t.Helper()
	root := t.TempDir()
	state := filepath.Join(root, "state dir")
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	argvPath := filepath.Join(root, "argv.txt")
	exe := filepath.Join(root, "wrangler")
	script := "#!/bin/sh\n" +
		"if [ -n \"$UNRELATED_SECRET\" ]; then exit 9; fi\n" +
		": > '" + argvPath + "'\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + argvPath + "'; done\n" +
		body + "\n"
	if err := os.WriteFile(exe, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(state, "wrangler.json")
	if err := os.WriteFile(cfg, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	account := mockTimerArtifactAccount
	env := []string{
		"PATH=/usr/bin:/bin",
		"CLOUDFLARE_ACCOUNT_ID=" + account,
		"CLOUDFLARE_API_TOKEN=synthetic-token",
	}
	tag := strings.Repeat("b", 12)
	message := strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("d", 12)
	return workerVersionWriteFixture{
		upload: WorkerVersionUploadRequest{
			WranglerPath: exe, ConfigPath: cfg, WorkDirectory: state,
			AccountID: account, Worker: mockTimerArtifactProduction,
			Tag: tag, Message: message, Env: env,
		},
		deploy: WorkerVersionDeployRequest{
			WranglerPath: exe, ConfigPath: cfg, WorkDirectory: state,
			AccountID: account, Worker: mockTimerArtifactProduction,
			VersionID: "22222222-2222-4222-8222-222222222222", Env: env,
		},
		argvPath: argvPath, configPath: cfg, pin: stageTestPin(t, exe),
	}
}

func TestWorkerVersionUploadOnePinnedCommand(t *testing.T) {
	f := testWorkerVersionWrite(t, "exit 0")
	guardCalls := 0
	result, err := UploadPinnedWorkerVersion(context.Background(), f.upload, f.pin, func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("start guard did not receive a bounded context")
		}
		guardCalls++
		if _, statErr := os.Stat(f.argvPath); !os.IsNotExist(statErr) {
			t.Fatal("process started before the start guard")
		}
		return nil
	})
	if err != nil || result.State != VersionAcknowledgedUnverified || guardCalls != 1 {
		t.Fatalf("state=%s err=%v guards=%d", result.State, err, guardCalls)
	}
	argv, err := os.ReadFile(f.argvPath)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"versions", "upload", "--config", f.configPath, "--tag", f.upload.Tag, "--message", f.upload.Message,
	}, "\n") + "\n"
	if string(argv) != want {
		t.Fatalf("argv mismatch:\n%q\nwant:\n%q", argv, want)
	}
}

func TestWorkerVersionDeployOnePinnedCommand(t *testing.T) {
	f := testWorkerVersionWrite(t, "exit 0")
	guardCalls := 0
	result, err := DeployPinnedWorkerVersion(context.Background(), f.deploy, f.pin, func(context.Context) error {
		guardCalls++
		if _, statErr := os.Stat(f.argvPath); !os.IsNotExist(statErr) {
			t.Fatal("process started before the start guard")
		}
		return nil
	})
	if err != nil || result.State != VersionAcknowledgedUnverified || guardCalls != 1 {
		t.Fatalf("state=%s err=%v guards=%d", result.State, err, guardCalls)
	}
	argv, err := os.ReadFile(f.argvPath)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"versions", "deploy", f.deploy.VersionID + "@100%", "--yes", "--config", f.configPath,
	}, "\n") + "\n"
	if string(argv) != want {
		t.Fatalf("argv mismatch:\n%q\nwant:\n%q", argv, want)
	}
}

func TestWorkerVersionWriteNoAmbientEnvironment(t *testing.T) {
	t.Setenv("UNRELATED_SECRET", "ambient-private")
	f := testWorkerVersionWrite(t, "exit 0")
	result, err := DeployPinnedWorkerVersion(context.Background(), f.deploy, f.pin, func(context.Context) error { return nil })
	if err != nil || result.State != VersionAcknowledgedUnverified {
		t.Fatalf("ambient environment leaked: state=%s err=%v", result.State, err)
	}
}

func TestWorkerVersionWriteUnknownEffectAndRedaction(t *testing.T) {
	f := testWorkerVersionWrite(t, "echo \"synthetic-private-detail $CLOUDFLARE_API_TOKEN\" >&2; exit 1")
	result, err := UploadPinnedWorkerVersion(context.Background(), f.upload, f.pin, func(context.Context) error { return nil })
	if err == nil || result.State != VersionUnknownEffect ||
		strings.Contains(err.Error(), "synthetic-private-detail") ||
		strings.Contains(err.Error(), "synthetic-token") {
		t.Fatalf("not fail-closed: state=%s err=%v", result.State, err)
	}
}

func TestWorkerVersionWriteDeniedGuardAndCanceledContext(t *testing.T) {
	f := testWorkerVersionWrite(t, "exit 0")
	guardCalls := 0
	result, err := UploadPinnedWorkerVersion(context.Background(), f.upload, f.pin, func(context.Context) error {
		guardCalls++
		return errors.New("synthetic guard detail")
	})
	if err == nil || result.State != VersionNotAttempted || guardCalls != 1 ||
		strings.Contains(err.Error(), "synthetic guard detail") {
		t.Fatalf("guard denial: state=%s err=%v guards=%d", result.State, err, guardCalls)
	}
	if _, statErr := os.Stat(f.argvPath); !os.IsNotExist(statErr) {
		t.Fatal("process started after guard denial")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	guardCalls = 0
	result, err = DeployPinnedWorkerVersion(ctx, f.deploy, f.pin, func(context.Context) error {
		guardCalls++
		return nil
	})
	if err == nil || result.State != VersionNotAttempted || guardCalls != 0 {
		t.Fatalf("canceled context: state=%s err=%v guards=%d", result.State, err, guardCalls)
	}
	if _, statErr := os.Stat(f.argvPath); !os.IsNotExist(statErr) {
		t.Fatal("process started after cancellation")
	}
}

func TestPinnedWorkerVersionWriteRejectsChangedPinBeforeGuard(t *testing.T) {
	f := testWorkerVersionWrite(t, "exit 0")
	if err := os.WriteFile(f.upload.WranglerPath, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	guardCalls := 0
	result, err := UploadPinnedWorkerVersion(context.Background(), f.upload, f.pin, func(context.Context) error {
		guardCalls++
		return nil
	})
	if err == nil || result.State != VersionNotAttempted || guardCalls != 0 {
		t.Fatalf("changed pin accepted: state=%s err=%v guards=%d", result.State, err, guardCalls)
	}
	if _, statErr := os.Stat(f.argvPath); !os.IsNotExist(statErr) {
		t.Fatal("process started after executable pin failure")
	}
}

func TestWorkerVersionWriteRejectsInvalidRequestBeforeStart(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(t *testing.T, f *workerVersionWriteFixture)
		deploy bool
	}{
		{name: "bad account", mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.upload.AccountID = strings.Repeat("b", 32)
		}},
		{name: "unknown worker", mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.upload.Worker = "fixture-worker"
		}},
		{name: "bad tag", mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.upload.Tag = "not-a-tag"
		}},
		{name: "bad message", mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.upload.Message = "short"
		}},
		{name: "extra environment", mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.upload.Env = append(f.upload.Env, "GITHUB_TOKEN=unexpected")
		}},
		{name: "missing account environment", mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.upload.Env = f.upload.Env[:1]
		}},
		{name: "empty token environment", mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.upload.Env = []string{"PATH=/usr/bin:/bin", "CLOUDFLARE_ACCOUNT_ID=" + f.upload.AccountID, "CLOUDFLARE_API_TOKEN="}
		}},
		{name: "duplicate environment", mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.upload.Env = append(f.upload.Env, "CI=true")
			f.upload.Env = append(f.upload.Env, "CI=false")
		}},
		{name: "newline environment", mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.upload.Env = append(f.upload.Env, "CI=true\nINJECTED=1")
		}},
		{name: "relative binary", mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.upload.WranglerPath = "wrangler"
		}},
		{name: "symlink config", mutate: func(t *testing.T, f *workerVersionWriteFixture) {
			link := filepath.Join(f.upload.WorkDirectory, "config-link.json")
			if err := os.Symlink(f.configPath, link); err != nil {
				t.Fatal(err)
			}
			f.upload.ConfigPath = link
		}},
		{name: "symlink binary", mutate: func(t *testing.T, f *workerVersionWriteFixture) {
			link := filepath.Join(f.upload.WorkDirectory, "wrangler-link")
			if err := os.Symlink(f.upload.WranglerPath, link); err != nil {
				t.Fatal(err)
			}
			f.upload.WranglerPath = link
		}},
		{name: "uppercase deploy version", deploy: true, mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.deploy.VersionID = "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA"
		}},
		{name: "non version deploy id", deploy: true, mutate: func(_ *testing.T, f *workerVersionWriteFixture) {
			f.deploy.VersionID = "latest"
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := testWorkerVersionWrite(t, "exit 0")
			tc.mutate(t, &f)
			guardCalls := 0
			hook := func(context.Context) error {
				guardCalls++
				return nil
			}
			var result WorkerVersionWriteResult
			var err error
			if tc.deploy {
				result, err = DeployPinnedWorkerVersion(context.Background(), f.deploy, f.pin, hook)
			} else {
				result, err = UploadPinnedWorkerVersion(context.Background(), f.upload, f.pin, hook)
			}
			if err == nil || result.State != VersionNotAttempted || guardCalls != 0 {
				t.Fatalf("invalid request accepted: state=%s err=%v guards=%d", result.State, err, guardCalls)
			}
			if _, statErr := os.Stat(f.argvPath); !os.IsNotExist(statErr) {
				t.Fatal("process started for an invalid request")
			}
		})
	}
}

func TestWorkerVersionWriteAcceptsOnlyPinnedAccountWorkerPairs(t *testing.T) {
	for _, worker := range []string{mockTimerArtifactProduction, mockTimerArtifactRehearsal} {
		t.Run(worker, func(t *testing.T) {
			f := testWorkerVersionWrite(t, "exit 0")
			f.upload.Worker = worker
			result, err := UploadPinnedWorkerVersion(context.Background(), f.upload, f.pin, func(context.Context) error { return nil })
			if err != nil || result.State != VersionAcknowledgedUnverified {
				t.Fatalf("pinned target rejected: state=%s err=%v", result.State, err)
			}
		})
	}
	for name, target := range map[string][2]string{
		"other account with pinned worker": {strings.Repeat("b", 32), mockTimerArtifactProduction},
		"members rehearsal is not pinned":  {mockTimerArtifactAccount, "mocktimer-members-rehearsal"},
	} {
		t.Run(name, func(t *testing.T) {
			f := testWorkerVersionWrite(t, "exit 0")
			f.upload.AccountID, f.upload.Worker = target[0], target[1]
			for i, item := range f.upload.Env {
				if strings.HasPrefix(item, "CLOUDFLARE_ACCOUNT_ID=") {
					f.upload.Env[i] = "CLOUDFLARE_ACCOUNT_ID=" + target[0]
				}
			}
			guardCalls := 0
			result, err := UploadPinnedWorkerVersion(context.Background(), f.upload, f.pin, func(context.Context) error {
				guardCalls++
				return nil
			})
			if err == nil || result.State != VersionNotAttempted || guardCalls != 0 {
				t.Fatalf("unreviewed target accepted: state=%s err=%v guards=%d", result.State, err, guardCalls)
			}
			if _, statErr := os.Stat(f.argvPath); !os.IsNotExist(statErr) {
				t.Fatal("process started for unreviewed target")
			}
		})
	}
}

func TestWorkerVersionWriteRequiresPinAndGuard(t *testing.T) {
	f := testWorkerVersionWrite(t, "exit 0")
	hook := func(context.Context) error { return nil }
	if result, err := UploadPinnedWorkerVersion(context.Background(), f.upload, "bad-pin", hook); err == nil || result.State != VersionNotAttempted {
		t.Fatalf("invalid pin accepted: %s %v", result.State, err)
	}
	if result, err := DeployPinnedWorkerVersion(context.Background(), f.deploy, f.pin, nil); err == nil || result.State != VersionNotAttempted {
		t.Fatalf("missing guard accepted: %s %v", result.State, err)
	}
	if _, statErr := os.Stat(f.argvPath); !os.IsNotExist(statErr) {
		t.Fatal("process started without a valid pin and guard")
	}
}
