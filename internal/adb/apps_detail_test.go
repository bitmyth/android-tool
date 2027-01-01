package adb

import "testing"

// 真实设备 `dumpsys package` 的节选（Android 14）。
const appDumpFixture = `Packages:
  Package [com.example.demo] (1a2b3c):
    userId=10234
    pkg=Package{7f00d1 com.example.demo}
    codePath=/data/app/~~Xy12==/com.example.demo-Ab34==/base.apk
    resourcePath=/data/app/~~Xy12==/com.example.demo-Ab34==/base.apk
    legacyNativeLibraryDir=/data/app/~~Xy12==/com.example.demo-Ab34==/lib/arm64
    primaryCpuAbi=arm64-v8a
    secondaryCpuAbi=null
    versionCode=12030 minSdk=26 targetSdk=34
    versionName=1.2.3
    splits=[base, config.arm64_v8a, config.zh]
    apkSigningVersion=3
    flags=[ HAS_CODE ALLOW_CLEAR_USER_DATA ALLOW_BACKUP ]
    privateFlags=[ PRIVATE_FLAG_ACTIVITIES_RESIZE_MODE ]
    dataDir=/data/user/0/com.example.demo
    supportsScreens=[small, medium, large, xlarge, resizeable, anyDensity]
    firstInstallTime=2025-03-01 10:22:31
    lastUpdateTime=2026-11-20 08:15:02
    installerPackageName=com.android.vending
    signatures=PackageSignatures{9ab1[8f22]}
    install permissions:
      android.permission.INTERNET: granted=true
      android.permission.CAMERA: granted=false
    User 0: ceDataInode=123456 installed=true hidden=false suspended=false stopped=false notLaunched=false enabled=0
      gids=[3003]
    requested permissions:
      android.permission.INTERNET
      android.permission.CAMERA
      android.permission.POST_NOTIFICATIONS
`

func TestParseAppDump(t *testing.T) {
	d := parseAppDump("com.example.demo", appDumpFixture)

	if d.VersionName != "1.2.3" {
		t.Errorf("versionName = %q", d.VersionName)
	}
	if d.VersionCode != 12030 {
		t.Errorf("versionCode = %d", d.VersionCode)
	}
	if d.MinSDK != 26 || d.TargetSDK != 34 {
		t.Errorf("sdk = %d/%d", d.MinSDK, d.TargetSDK)
	}
	if d.UID != 10234 {
		t.Errorf("uid = %d", d.UID)
	}
	if d.CodePath != "/data/app/~~Xy12==/com.example.demo-Ab34==/base.apk" {
		t.Errorf("codePath = %q", d.CodePath)
	}
	if d.DataDir != "/data/user/0/com.example.demo" {
		t.Errorf("dataDir = %q", d.DataDir)
	}
	if d.PrimaryABI != "arm64-v8a" || d.SecondaryABI != "" {
		t.Errorf("abi = %q/%q", d.PrimaryABI, d.SecondaryABI)
	}
	if len(d.Splits) != 3 || d.Splits[1] != "config.arm64_v8a" {
		t.Errorf("splits = %v", d.Splits)
	}
	if d.SigningScheme != "3" {
		t.Errorf("signing = %q", d.SigningScheme)
	}
	if len(d.Flags) != 3 || d.Flags[0] != "HAS_CODE" {
		t.Errorf("flags = %v", d.Flags)
	}
	if len(d.PrivateFlags) != 1 {
		t.Errorf("privateFlags = %v", d.PrivateFlags)
	}
	if d.FirstInstall != "2025-03-01 10:22:31" || d.LastUpdate != "2026-11-20 08:15:02" {
		t.Errorf("times = %q / %q", d.FirstInstall, d.LastUpdate)
	}
	if d.Installer != "com.android.vending" {
		t.Errorf("installer = %q", d.Installer)
	}
	if !d.Installed || !d.Enabled || d.Stopped || d.Hidden || d.NotLaunched {
		t.Errorf("state = installed:%v enabled:%v stopped:%v hidden:%v notLaunched:%v",
			d.Installed, d.Enabled, d.Stopped, d.Hidden, d.NotLaunched)
	}
	if len(d.Requested) != 3 || d.Requested[2] != "android.permission.POST_NOTIFICATIONS" {
		t.Errorf("requested = %v", d.Requested)
	}
	if !d.Granted["android.permission.INTERNET"] {
		t.Errorf("INTERNET 应为已授予: %v", d.Granted)
	}
	if granted, ok := d.Granted["android.permission.CAMERA"]; !ok || granted {
		t.Errorf("CAMERA 应记录为未授予: %v", d.Granted)
	}
}

func TestParseAppDumpMissingPackage(t *testing.T) {
	d := parseAppDump("com.nope", "")
	if d.Installed {
		t.Errorf("空输出不应标记为已安装")
	}
}

func TestBracketList(t *testing.T) {
	if got := bracketList("[base, config.zh]"); len(got) != 2 || got[1] != "config.zh" {
		t.Errorf("bracketList = %v", got)
	}
	if got := bracketList("null"); got != nil {
		t.Errorf("null 应返回 nil, 得到 %v", got)
	}
	if got := bracketList("[]"); got != nil {
		t.Errorf("空列表应返回 nil, 得到 %v", got)
	}
}
