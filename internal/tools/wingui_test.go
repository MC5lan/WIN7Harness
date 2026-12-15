package tools

import "testing"

func TestParseKeyTokenModifiers(t *testing.T) {
	events, err := parseKeyToken("ctrl+shift+esc")
	if err != nil {
		t.Fatal(err)
	}
	// ctrl↓ shift↓ esc↓ esc↑ shift↑ ctrl↑
	if len(events) != 6 {
		t.Fatalf("事件数 %d，期望 6", len(events))
	}
	if events[0].vk != 0x11 || events[0].up {
		t.Fatalf("第一个事件应是 ctrl 按下: %+v", events[0])
	}
	if events[1].vk != 0x10 || events[1].up {
		t.Fatalf("第二个事件应是 shift 按下: %+v", events[1])
	}
	if events[2].vk != 0x1B || events[2].up {
		t.Fatalf("第三个事件应是 esc 按下: %+v", events[2])
	}
	if !events[3].up || events[3].vk != 0x1B {
		t.Fatalf("第四个事件应是 esc 抬起: %+v", events[3])
	}
	if !events[4].up || events[4].vk != 0x10 {
		t.Fatalf("第五个事件应是 shift 抬起: %+v", events[4])
	}
	if !events[5].up || events[5].vk != 0x11 {
		t.Fatalf("最后一个事件应是 ctrl 抬起: %+v", events[5])
	}
}

func TestParseKeyTokenSingle(t *testing.T) {
	events, err := parseKeyToken("ENTER")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].vk != 0x0D || !events[1].up {
		t.Fatalf("enter 应展开为按下/抬起: %+v", events)
	}
	events, err = parseKeyToken("a")
	if err != nil {
		t.Fatal(err)
	}
	if events[0].vk != 'A' {
		t.Fatalf("字母 a 的虚拟键应是 A(0x41)，实际 %+v", events[0])
	}
}

func TestParseKeyTokenErrors(t *testing.T) {
	for _, in := range []string{"", "ctrl+", "hyper+x", "?"} {
		if _, err := parseKeyToken(in); err == nil {
			t.Fatalf("%q 应该报错", in)
		}
	}
}
