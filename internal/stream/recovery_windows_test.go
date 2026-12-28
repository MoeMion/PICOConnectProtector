package stream

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func TestServiceAccessRoundTrip(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:(A;;GA;;;SY)(A;;GA;;;BA)(A;;CCLCSWLOCRRC;;;IU)")
	if err != nil {
		t.Fatal(err)
	}
	original := sd.String()
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	granted, err := updateACL(acl, user.User.Sid, true)
	if err != nil {
		t.Fatal(err)
	}
	if granted.AceCount != acl.AceCount+1 {
		t.Fatal("没有单独添加启停权限")
	}
	if _, err := updateACL(granted, user.User.Sid, true); err == nil {
		t.Fatal("重复授权会影响原有权限")
	}
	reverted, err := updateACL(granted, user.User.Sid, false)
	if err != nil {
		t.Fatal(err)
	}
	result, err := windows.NewSecurityDescriptor()
	if err != nil {
		t.Fatal(err)
	}
	if err := result.SetDACL(reverted, true, false); err != nil {
		t.Fatal(err)
	}
	if result.String() != original {
		t.Fatal("撤销后权限发生变化", result.String())
	}
}

func TestRecoveryDecisions(t *testing.T) {
	const own, console = 9, 6
	for _, tc := range []struct {
		agent, capture          component
		ready, restart, foreign bool
	}{
		{component{1, console}, component{2, console}, true, false, false},
		{component{1, console}, component{2, own}, false, false, false},
		{component{1, own}, component{2, own}, false, true, false},
		{component{1, console}, component{}, false, false, false},
		{component{}, component{2, own}, false, true, false},
		{component{1, console}, component{2, 8}, false, false, true},
		{component{1, 8}, component{2, own}, false, true, true},
	} {
		p := components{agent: tc.agent, capture: tc.capture, captureParent: tc.agent.pid}
		if p.ready(console) != tc.ready || p.needsService(console) != tc.restart || (p.checkSessions(own, console) != nil) != tc.foreign {
			t.Errorf("会话判定错误 %+v", tc)
		}
	}
	orphan := components{agent: component{1, console}, capture: component{2, console}, captureParent: 3}
	if orphan.ready(console) || orphan.needsService(console) {
		t.Fatal("服务重启后遗留的采集进程只需重建客户端")
	}
}

func TestInstalledComponents(t *testing.T) {
	if os.Getenv("PICO_TEST_COMPONENTS") != "1" {
		t.Skip("需要本机已启动 PICO 互联")
	}
	var own uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &own); err != nil {
		t.Fatal(err)
	}
	console := windows.WTSGetActiveConsoleSessionId()
	available, err := ConsoleAvailable(own, console)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("远程会话已断开且物理控制台可用", available)
	sid, err := sessionUser()
	if err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil || !sid.Equals(user.User.Sid) {
		t.Fatal("会话账户与当前账户不匹配", err)
	}
	access, err := HasServiceAccess()
	if err != nil {
		t.Fatal(err)
	}
	t.Log("当前账户可启停服务", access)
	service, err := openService(windows.SERVICE_QUERY_STATUS)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	p, err := inspectComponents(service)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("当前会话 %d，物理控制台 %d，组件 %+v", own, console, p)
	c, err := findClient(own, installed())
	if err != nil || c == nil {
		t.Fatalf("未发现客户端 %v", err)
	}
	defer windows.CloseHandle(c.handle)
	if err := c.idle(); err != nil {
		t.Fatal(err)
	}
	t.Log("客户端空闲", c.pid)
	restart := os.Getenv("PICO_TEST_RESTART_SERVICE") == "1"
	if !restart && os.Getenv("PICO_TEST_REOPEN") != "1" {
		return
	}
	if !p.ready(console) || windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("需要正常的控制台采集和普通用户权限")
	}
	if restart {
		control, err := openService(windows.SERVICE_QUERY_STATUS | controlRights)
		if err != nil {
			t.Fatal(err)
		}
		defer control.Close()
		if err := restartService(control); err != nil {
			t.Fatal(err)
		}
		after, err := waitComponents(service, func(next components) bool { return next.agent.pid != 0 && next.host != p.host })
		t.Logf("重启服务后 %+v", after)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := c.recreateCapture(service, console); err != nil {
		t.Fatal(err)
	}
	current, err := inspectComponents(service)
	t.Logf("客户端启动后 %+v %v", current, err)
	if err != nil || !current.ready(console) || current.capture.pid == p.capture.pid {
		t.Error("采集未重建")
	}
}
