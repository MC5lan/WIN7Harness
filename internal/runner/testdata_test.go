package runner

import (
	"path/filepath"
	"testing"
)

func TestM7TestdataScenariosLoadAndCoverage(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "runner", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 20 {
		t.Fatalf("testdata/runner 场景数=%d，期望 20", len(files))
	}
	names := map[string]bool{}
	actions := map[string]bool{}
	expects := map[string]bool{}
	var hasWaitMS, hasWaitLocator, hasFrame, hasSoft, hasSetup, hasTeardown, hasMock, hasMockClear, hasStorage, hasExpectStorage bool
	for _, f := range files {
		sc, err := LoadFile(f)
		if err != nil {
			t.Fatalf("加载 %s 失败：%v", filepath.Base(f), err)
		}
		if names[sc.Name] {
			t.Fatalf("场景名重复：%s", sc.Name)
		}
		names[sc.Name] = true
		if len(sc.Setup) > 0 {
			hasSetup = true
		}
		if len(sc.Teardown) > 0 {
			hasTeardown = true
		}
		for _, group := range [][]Step{sc.Setup, sc.Steps, sc.Teardown} {
			for _, st := range group {
				if st.Action != "" {
					actions[st.Action] = true
				}
				if st.Expect != "" {
					expects[st.Expect] = true
				}
				if st.HasWait {
					hasWaitMS = true
				}
				if st.Action == "wait" {
					hasWaitLocator = true
				}
				if st.Frame != "" {
					hasFrame = true
				}
				if st.Soft {
					hasSoft = true
				}
				if st.Mock != nil {
					hasMock = true
				}
				if st.MockClear {
					hasMockClear = true
				}
				if st.Storage != nil {
					hasStorage = true
				}
				if st.ExpectStorage != nil {
					hasExpectStorage = true
				}
			}
		}
	}
	for _, want := range []string{"click", "fill", "type", "press", "select", "check", "uncheck", "hover", "focus", "scroll", "wait", "upload", "download", "pdf"} {
		if !actions[want] {
			t.Errorf("20 场景未覆盖 action=%s", want)
		}
	}
	for _, want := range []string{"visible", "hidden", "attached", "detached", "text", "url", "count", "value", "attribute"} {
		if !expects[want] {
			t.Errorf("20 场景未覆盖 expect=%s", want)
		}
	}
	if !hasWaitMS || !hasWaitLocator || !hasFrame || !hasSoft || !hasSetup || !hasTeardown || !hasMock || !hasMockClear || !hasStorage || !hasExpectStorage {
		t.Errorf("20 场景覆盖缺失：waitMS=%v waitLocator=%v frame=%v soft=%v setup=%v teardown=%v mock=%v clear=%v storage=%v expectStorage=%v",
			hasWaitMS, hasWaitLocator, hasFrame, hasSoft, hasSetup, hasTeardown, hasMock, hasMockClear, hasStorage, hasExpectStorage)
	}
}
