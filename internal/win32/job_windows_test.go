//go:build windows

package win32

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// 32/64 位布局必须和 Win32 头文件一致，否则 SetInformationJobObject
// 返回 ERROR_BAD_LENGTH，内存/CPU 限额和 KillOnClose 会静默失效。
func TestJobExtendedLimitLayout(t *testing.T) {
	wantBasic := uintptr(44)
	wantFull := uintptr(112)
	if runtime.GOARCH == "amd64" {
		wantBasic = 64
		wantFull = 144
	}
	if got := unsafe.Sizeof(jobBasicLimit{}); got != wantBasic {
		t.Fatalf("jobBasicLimit 大小 = %d，期望 %d", got, wantBasic)
	}
	if got := unsafe.Sizeof(jobExtendedLimit{}); got != wantFull {
		t.Fatalf("jobExtendedLimit 大小 = %d，期望 %d", got, wantFull)
	}
}

// Exercise the native API on an expendable child, never on the test runner.
func TestAssignJobOwnChild(t *testing.T) {
	if os.Getenv("W7H_JOB_TEST_CHILD") == "1" {
		fmt.Println("job-child-ready")
		time.Sleep(15 * time.Second)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestAssignJobOwnChild$")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), "W7H_JOB_TEST_CHILD=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	if msg, err := bufio.NewReader(out).ReadString('\n'); err != nil || strings.TrimSpace(msg) != "job-child-ready" {
		t.Fatalf("child handshake: %q %v", msg, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	j, ok := AssignJob(cmd.Process.Pid, JobLimits{})
	if !ok {
		// Windows 7 does not allow nesting under a launcher's job.
		h, e := syscall.OpenProcess(0x0400, false, uint32(cmd.Process.Pid))
		if e == nil {
			defer syscall.CloseHandle(h)
			var inJob int32
			r, _, _ := pcall(dKernel32.NewProc("IsProcessInJob"), uintptr(h), 0, uintptr(unsafe.Pointer(&inJob)))
			if r != 0 && inJob != 0 {
				t.Skip("child is already in a launcher job; nested assignment unavailable")
			}
		}
		t.Fatal("could not assign a live child to a job")
	}
	CloseHandle(j)
	select {
	case <-done:
		// Kill-on-close can report exit status 0. The sleeping child must
		// terminate before its 15-second normal lifetime.
	case <-time.After(5 * time.Second):
		t.Fatal("closing job did not terminate child")
	}
}
