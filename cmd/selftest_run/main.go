// selftest_run 是端到端自检的命令行入口：不依赖 Win32 界面，
// 直接跑 internal/selftest 的用例并打印汇总，供交叉编译前的回归使用。
// 用法：go run ./cmd/selftest_run [-out 报告目录] <沙箱目录>
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"win7harness/internal/selftest"
)

func main() {
	outDir := flag.String("out", "", "报告输出目录（Markdown + JSON）；留空只打印")
	flag.Parse()
	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "用法：selftest_run [-out 报告目录] <沙箱目录>")
		os.Exit(2)
	}
	rep := selftest.Run(selftest.Options{
		WorkDir: flag.Arg(0),
		Timeout: 60 * time.Second,
	})
	fmt.Print(rep.Text())
	fmt.Printf("\nPASS=%d FAIL=%d SKIP=%d TOTAL=%d\n",
		rep.Count(selftest.StatusPass), rep.Count(selftest.StatusFail),
		rep.Count(selftest.StatusSkip), rep.Total())
	if *outDir != "" {
		md, js, err := rep.WriteReport(*outDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "写自检报告失败：", err)
			os.Exit(2)
		}
		fmt.Println("报告：", md)
		fmt.Println("报告：", js)
	}
	if !rep.OK() {
		os.Exit(1)
	}
}
