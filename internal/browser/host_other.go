//go:build !windows

package browser

func RunHostCLI(args []string) int { return 1 }

func ResolveWebView2Runtime() (string, error) { return "", ErrUnsupportedPlatform }
