package stream

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const permissionArg = "--pico-service-access"

// 提权进程仅修改固定服务上当前账户的启停权限，不运行客户端，不加载托盘和 WebView。
func HandlePermissionRequest() {
	if len(os.Args) < 2 || os.Args[1] != permissionArg {
		return
	}
	if len(os.Args) != 4 || (os.Args[2] != "grant" && os.Args[2] != "revoke") || !windows.GetCurrentProcessToken().IsElevated() {
		os.Exit(1)
	}
	sid, err := sessionUser()
	if err != nil || sid.String() != os.Args[3] {
		os.Exit(2)
	}
	if err := setServiceAccess(sid, os.Args[2] == "grant"); err != nil {
		os.Exit(3)
	}
	os.Exit(0)
}

// 使用交互会话的账户。标准用户可以由另一位管理员确认 UAC。
func sessionUser() (*windows.SID, error) {
	query := wts.NewProc("WTSQuerySessionInformationW")
	read := func(field uintptr) (string, error) {
		var data *uint16
		var size uint32
		if ok, _, err := query.Call(0, 0xffffffff, field, uintptr(unsafe.Pointer(&data)), uintptr(unsafe.Pointer(&size))); ok == 0 {
			return "", err
		}
		defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(data)))
		return windows.UTF16PtrToString(data), nil
	}
	name, err := read(5) // WTSUserName
	if err != nil {
		return nil, err
	}
	domain, err := read(7) // WTSDomainName
	if err != nil {
		return nil, err
	}
	sid, _, _, err := windows.LookupSID("", domain+"\\"+name)
	return sid, err
}

func updateACL(acl *windows.ACL, sid *windows.SID, grant bool) (*windows.ACL, error) {
	if acl == nil {
		return nil, errors.New("服务没有访问控制列表")
	}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return nil, err
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE && ace.Header.AceType != windows.ACCESS_DENIED_ACE_TYPE {
			continue
		}
		if !sid.Equals((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			continue
		}
		// 避免合并或删除系统管理员已单独为此用户配置的权限。
		if grant || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags != 0 || ace.Mask != controlRights {
			return nil, errors.New("当前用户已有独立的服务权限设置")
		}
		if ok, _, err := windows.NewLazySystemDLL("advapi32.dll").NewProc("DeleteAce").Call(uintptr(unsafe.Pointer(acl)), uintptr(i)); ok == 0 {
			return nil, err
		}
		return acl, nil
	}
	if !grant {
		return acl, nil
	}
	var pin runtime.Pinner
	pin.Pin(sid)
	defer pin.Unpin()
	return windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: controlRights, AccessMode: windows.GRANT_ACCESS,
		Trustee: windows.TRUSTEE{TrusteeForm: windows.TRUSTEE_IS_SID, TrusteeType: windows.TRUSTEE_IS_USER, TrusteeValue: windows.TrusteeValueFromSID(sid)},
	}}, acl)
}

func setServiceAccess(sid *windows.SID, grant bool) error {
	service, err := openService(windows.READ_CONTROL | windows.WRITE_DAC)
	if err != nil {
		return err
	}
	defer service.Close()
	sd, err := windows.GetSecurityInfo(service.Handle, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	updated, err := updateACL(acl, sid, grant)
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(service.Handle, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION, nil, nil, updated, nil)
}

func HasServiceAccess() (bool, error) {
	service, err := openService(controlRights | windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("无法打开 PICO 服务 %w", err)
	}
	return true, service.Close()
}

func RequestAccess(hwnd uintptr, enable bool) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	sid := user.User.Sid.String()
	action := "revoke"
	if enable {
		action = "grant"
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	// SHELLEXECUTEINFOW，等待提权进程返回后才更新开关。
	var info struct {
		size, mask                        uint32
		hwnd                              uintptr
		verb, file, params, dir           *uint16
		show                              int32
		instance, idList, class, classKey uintptr
		hotKey                            uint32
		icon                              uintptr
		process                           windows.Handle
	}
	info.size = uint32(unsafe.Sizeof(info))
	info.hwnd = hwnd
	info.mask = 0x40 | 0x100 | 0x400 // SEE_MASK_NOCLOSEPROCESS | SEE_MASK_NOASYNC | SEE_MASK_FLAG_NO_UI
	info.verb, _ = windows.UTF16PtrFromString("runas")
	info.file, _ = windows.UTF16PtrFromString(exe)
	info.params, _ = windows.UTF16PtrFromString(permissionArg + " " + action + " " + sid)
	run := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	if ok, _, err := run.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errors.New("已取消授权")
		}
		return err
	}
	defer windows.CloseHandle(info.process)
	if _, err := windows.WaitForSingleObject(info.process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.process, &code); err != nil {
		return err
	}
	if code == 2 {
		return errors.New("请使用当前账户确认授权")
	}
	if code != 0 {
		return errors.New("无法更新 PICO 服务权限")
	}
	return nil
}
