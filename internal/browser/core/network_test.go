package core

import (
	"testing"
	"time"
)

func TestNetworkConditionsPresets(t *testing.T) {
	off, err := NetworkConditionsForPreset("offline")
	if err != nil || !off.Offline || off.Latency != 0 || off.DownloadThroughput != 0 {
		t.Fatalf("offline 预设异常：%+v err=%v", off, err)
	}
	slow, err := NetworkConditionsForPreset("SLOW-3G")
	if err != nil || slow.Offline || slow.Latency != 400*time.Millisecond || slow.DownloadThroughput != 50*1024 || slow.UploadThroughput != 50*1024 {
		t.Fatalf("slow-3g 预设异常：%+v err=%v", slow, err)
	}
	fast, err := NetworkConditionsForPreset("fast-3g")
	if err != nil || fast.Offline || fast.Latency != 150*time.Millisecond || fast.DownloadThroughput != 200*1024 || fast.UploadThroughput != 96*1024 {
		t.Fatalf("fast-3g 预设异常：%+v err=%v", fast, err)
	}
	if _, err := NetworkConditionsForPreset("unknown"); err == nil {
		t.Fatal("未知预设应报错")
	}
}

func TestNetworkConditionsValidateAndNeutral(t *testing.T) {
	if !(NetworkConditions{}).IsNeutral() {
		t.Fatal("零值应为 neutral")
	}
	if NetworkConditionsOffline.IsNeutral() || NetworkConditionsSlow3G.IsNeutral() {
		t.Fatal("离线/限速不应为 neutral")
	}
	if err := (NetworkConditions{Latency: -1}).Validate(); err == nil {
		t.Fatal("负延迟应报错")
	}
	if err := (NetworkConditions{DownloadThroughput: -1}).Validate(); err == nil {
		t.Fatal("负吞吐应报错")
	}
	if err := (NetworkConditions{UploadThroughput: -1}).Validate(); err == nil {
		t.Fatal("负上行吞吐应报错")
	}
	if err := NetworkConditionsSlow3G.Validate(); err != nil {
		t.Fatalf("合法条件不应报错：%v", err)
	}
}
