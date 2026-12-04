package doctor

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// avdHardware maps a system image ABI to the emulator's hw.cpu.arch value.
func avdHardware(abi string) (string, error) {
	switch abi {
	case "arm64-v8a":
		return "arm64", nil
	case "x86_64":
		return "x86_64", nil
	}
	return "", errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("unsupported system image ABI %q", abi))
}

// avdConfig renders config.ini in the fixed key order of the writer (version spec.WriterVersion).
func avdConfig(spec buildinfo.AVDSpec, abi string) (string, error) {
	cpu, err := avdHardware(abi)
	if err != nil {
		return "", err
	}
	tv := spec.Tag == "android-tv"
	kv := [][2]string{
		{"AvdId", spec.Name},
		{"abi.type", abi},
		{"avd.ini.displayname", spec.Name},
		{"avd.ini.encoding", "UTF-8"},
		{"disk.dataPartition.size", fmt.Sprintf("%dM", spec.DataPartitionMb)},
		{"fastboot.forceColdBoot", "yes"},
		{"hw.cpu.arch", cpu},
		{"hw.dPad", "yes"}, // android-tv only, dropped below
		{"hw.keyboard", "yes"},
		{"hw.lcd.density", fmt.Sprint(spec.LCDDensity)},
		{"hw.lcd.height", fmt.Sprint(spec.LCDHeight)},
		{"hw.lcd.width", fmt.Sprint(spec.LCDWidth)},
		{"hw.ramSize", fmt.Sprint(spec.RAMMb)},
		{"image.sysdir.1", fmt.Sprintf("system-images/android-%d/%s/%s/", spec.APILevel, spec.Tag, abi)},
		{"tag.id", spec.Tag},
		{"tag.display", "Android TV"}, // android-tv only, dropped below
		{"PlayStore.enabled", "false"},
		{"fahis.writerVersion", fmt.Sprint(spec.WriterVersion)},
	}
	var b strings.Builder
	for _, p := range kv {
		if !tv && (p[0] == "hw.dPad" || p[0] == "tag.display") {
			continue
		}
		b.WriteString(p[0] + "=" + p[1] + "\n")
	}
	return b.String(), nil
}

// WriteAVD writes sdkRoot/avd/<name>.ini and sdkRoot/avd/<name>.avd/config.ini. It refuses a name that is not
// fahis-*, a symlinked avd directory, index or AVD folder, and an existing AVD of that name that Fahis did not
// write; a refusal changes nothing.
func WriteAVD(sdkRoot string, spec buildinfo.AVDSpec, abi string) error {
	cfg, err := checkAVD(spec, abi)
	if err != nil {
		return err
	}
	root, err := openRealDir(sdkRoot, sdkRoot, true)
	if err != nil {
		return err
	}
	defer root.Close()
	return writeAVD(root, sdkRoot, spec, cfg)
}

// checkAVD validates the AVD name and renders its config.ini, before anything is touched.
func checkAVD(spec buildinfo.AVDSpec, abi string) (string, error) {
	if !strings.HasPrefix(spec.Name, "fahis-") {
		return "", errcode.New(errcode.PolicyDenied, fmt.Sprintf("refusing AVD %q: Fahis only writes fahis-* AVDs", spec.Name))
	}
	if err := buildinfo.ValidPathComponent(spec.Name); err != nil {
		return "", errcode.Wrap(errcode.PolicyDenied, "refusing AVD name", err)
	}
	return avdConfig(spec, abi)
}

// avdMarker is the line every config.ini Fahis writes carries.
const avdMarker = "\nfahis.writerVersion="

// writeAVD writes the AVD of spec through root, the managed SDK directory at sdkRoot.
func writeAVD(root *os.Root, sdkRoot string, spec buildinfo.AVDSpec, cfg string) error {
	avdAbs, err := filepath.Abs(filepath.Join(sdkRoot, "avd"))
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "resolve AVD root", err)
	}
	info, err := root.Lstat("avd")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := root.Mkdir("avd", 0o755); err != nil {
			return errcode.Wrap(errcode.DriverError, "create AVD directory", err)
		}
	case err != nil:
		return errcode.Wrap(errcode.DriverError, "inspect the AVD directory", err)
	case info.Mode()&fs.ModeSymlink != 0:
		return symlinkDenied("avd")
	case !info.IsDir():
		return errcode.New(errcode.PolicyDenied, "avd is not a directory")
	}
	avd, err := root.OpenRoot("avd")
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "open the AVD directory", err)
	}
	defer avd.Close()

	dirName, iniName := spec.Name+".avd", spec.Name+".ini"
	dirAbs := filepath.Join(avdAbs, dirName)
	dirOurs, err := ownedAVDDir(avd, dirName, dirAbs)
	if err != nil {
		return err
	}
	if err := checkAVDIndex(avd, iniName, dirAbs, dirOurs, spec.Name); err != nil {
		return err
	}
	if !dirOurs {
		if err := avd.Mkdir(dirName, 0o755); err != nil {
			return errcode.Wrap(errcode.DriverError, "create AVD directory", err)
		}
	}
	ini := fmt.Sprintf("avd.ini.encoding=UTF-8\npath=%s\npath.rel=avd/%s.avd\ntarget=android-%d\n", dirAbs, spec.Name, spec.APILevel)
	if err := writeFileAtomic(avd, filepath.Join(dirName, "config.ini"), []byte(cfg), 0o644); err != nil {
		return err
	}
	return writeFileAtomic(avd, iniName, []byte(ini), 0o644)
}

// ownedAVDDir reports whether the AVD folder exists and is Fahis's: a real directory whose config.ini is a regular
// file carrying the writer marker. A folder that exists and is not Fahis's is POLICY_DENIED.
func ownedAVDDir(avd *os.Root, dirName, dirAbs string) (bool, error) {
	info, err := avd.Lstat(dirName)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, errcode.Wrap(errcode.DriverError, "inspect "+dirAbs, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return false, symlinkDenied(filepath.Join("avd", dirName))
	}
	if !info.IsDir() {
		return false, errcode.New(errcode.PolicyDenied, fmt.Sprintf("refusing to modify %s: it is not a directory", dirAbs))
	}
	cfgRel := filepath.Join(dirName, "config.ini")
	ci, err := avd.Lstat(cfgRel)
	if err != nil || !ci.Mode().IsRegular() {
		return false, errcode.New(errcode.PolicyDenied, fmt.Sprintf("refusing to modify %s: it has no Fahis config", dirAbs))
	}
	old, err := avd.ReadFile(cfgRel)
	if err != nil || !strings.Contains(string(old), avdMarker) {
		return false, errcode.New(errcode.PolicyDenied, fmt.Sprintf("refusing to modify %s: it was not written by Fahis", dirAbs))
	}
	return true, nil
}

// checkAVDIndex accepts a missing <name>.ini, or one that is a regular file whose path= is the managed AVD folder
// when that folder is Fahis's. Anything else is an AVD Fahis does not manage.
func checkAVDIndex(avd *os.Root, iniName, dirAbs string, dirOurs bool, name string) error {
	info, err := avd.Lstat(iniName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "inspect the AVD index", err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return symlinkDenied(filepath.Join("avd", iniName))
	}
	notOurs := errcode.New(errcode.PolicyDenied, fmt.Sprintf("AVD %s already exists and is not managed by Fahis", name))
	if !info.Mode().IsRegular() || !dirOurs {
		return notOurs
	}
	b, err := avd.ReadFile(iniName)
	if err != nil {
		return notOurs
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "path="); ok && v == dirAbs {
			return nil
		}
	}
	return notOurs
}
