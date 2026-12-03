package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"waldo"
)

func update(args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "用法: waldo update")
		return 2
	}
	bin, err := os.Executable()
	if err == nil {
		bin, err = filepath.EvalSymlinks(bin)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "waldo: 无法定位当前程序: %v\n", err)
		return 1
	}
	// Serialize updates of the launcher and companions in the same directory.
	dir, err := os.Open(filepath.Dir(bin))
	if err != nil {
		fmt.Fprintf(os.Stderr, "waldo: 无法打开安装目录: %v\n", err)
		return 1
	}
	defer dir.Close()
	if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		if errors.Is(err, unix.EWOULDBLOCK) {
			fmt.Fprintln(os.Stderr, "waldo: 此目录已有更新正在进行")
		} else {
			fmt.Fprintf(os.Stderr, "waldo: 无法锁定安装目录: %v\n", err)
		}
		return 1
	}
	cmd := exec.Command("sh", "-s", "--", "--update-path", bin)
	cmd.Stdin = strings.NewReader(waldo.ReleaseInstallScript)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	// The installer retains the lock during cleanup even if this process exits.
	cmd.ExtraFiles = []*os.File{dir}
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() > 0 {
			return exit.ExitCode()
		}
		fmt.Fprintf(os.Stderr, "waldo: 更新失败: %v\n", err)
		return 1
	}
	return 0
}
