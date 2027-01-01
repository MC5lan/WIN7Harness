package tools

import "testing"

// OPT-006 回归：StartBackgroundSandboxed 在注册任务后、进程句柄挂接前
// 会短暂释放 bgStore 锁。若 task_kill 恰好命中这个窗口，旧实现只记录
// killed=true 但丢掉 kill 请求；进程随后启动并一直运行到 TTL。setProc
// 必须把这次早到的终止请求传回启动路径。
func TestOPT006SetProcReportsEarlyKill(t *testing.T) {
	task := &bgTask{killed: true}
	if !task.setProc(&bgProc{}) {
		t.Fatal("进程挂接前的 kill 请求必须被 setProc 观察到")
	}
	if task.getProc() == nil {
		t.Fatal("setProc 应保留进程句柄，供后续状态/清理路径使用")
	}
}

func TestOPT006SetProcWithoutKillIsClean(t *testing.T) {
	task := &bgTask{}
	if task.setProc(&bgProc{}) {
		t.Fatal("没有早到的 kill 请求时不应报告 killed")
	}
}
