package apptime

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

// TestEmbeddedTimezoneFallbackWithoutSystemZoneinfo runs a static binary in a
// chroot that holds nothing but that binary, like the scratch-style runtime
// image: no /usr/share/zoneinfo, no GOROOT. Loading America/New_York there only
// works through the embedded time/tzdata.
func TestEmbeddedTimezoneFallbackWithoutSystemZoneinfo(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("chroot smoke test needs linux")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("go toolchain not found: %v", err)
	}

	root := t.TempDir()
	// The unprivileged chroot process must be able to traverse the temp dir.
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	build := exec.Command(goBin, "build", "-o", filepath.Join(root, "tzsmoke"), "./testdata/tzsmoke")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build tzsmoke: %v\n%s", err, out)
	}

	run := exec.Command("/tzsmoke")
	run.Env = []string{}
	run.SysProcAttr = &syscall.SysProcAttr{
		Chroot:     root,
		Cloneflags: syscall.CLONE_NEWUSER,
		UidMappings: []syscall.SysProcIDMap{
			{ContainerID: 0, HostID: os.Getuid(), Size: 1},
		},
		GidMappings: []syscall.SysProcIDMap{
			{ContainerID: 0, HostID: os.Getgid(), Size: 1},
		},
	}
	out, err := run.CombinedOutput()
	if err != nil {
		if os.Geteuid() != 0 && strings.Contains(err.Error(), "operation not permitted") {
			t.Skipf("cannot create a user namespace to chroot: %v", err)
		}
		t.Fatalf("run tzsmoke in chroot: %v\n%s", err, out)
	}
	if got, want := strings.TrimSpace(string(out)), "America/New_York EST EDT"; got != want {
		t.Fatalf("tzsmoke = %q, want %q", got, want)
	}
}
