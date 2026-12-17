package main

// IDI_APPLICATION comes from the executable's icon group. The handles
// returned by LoadImage with LR_SHARED are owned by Windows.
func appIcon(small bool) uintptr {
	instance, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	if instance == 0 {
		return 0
	}
	metric := uintptr(11) // SM_CXICON
	if small {
		metric = 49
	} // SM_CXSMICON
	size, _, _ := user.NewProc("GetSystemMetrics").Call(metric)
	icon, _, _ := user.NewProc("LoadImageW").Call(instance, 32512, 1, size, size, 0x8000)
	return icon
}
