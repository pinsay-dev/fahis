// Package driver defines the platform driver contracts (SPEC §4.2) and capability types (SPEC §4.3).
// Drivers return typed platform observations and operation results. They do not parse tests, normalize
// Arabic, score repairs, compare images or render reports.
package driver

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
)

// ErrDeviceGone is carried by an error when the device a session drives is no longer connected.
var ErrDeviceGone = errors.New("device is no longer connected")

// ErrAppCrashed is carried by Observe's PRECONDITION_FAILED error when the app under test crashed and no screen can be
// read after it (an iPhone behind an Appium hub), and by a target's error when the app crashed while its session was set
// up (a setup launch, an iPhone's session) or ends again and again as it starts (Android's restart loop): the runner reports a failed test, not a failed tool. A driver that still reads a screen reports RawObservation.AppCrash.
var ErrAppCrashed = errors.New("no screen to read after a crash")

// AppCrashedMessage or AppKeepsEndingMessage starts the message of every error that carries ErrAppCrashed: a worker reads
// it in its tool's answer, which has no cause (SaysAppCrashed).
const (
	AppCrashedMessage     = "the app under test crashed"
	AppKeepsEndingMessage = "the app under test keeps ending as it starts"
)

// SaysAppCrashed reports whether message is that of an error that carries ErrAppCrashed.
func SaysAppCrashed(message string) bool {
	return strings.HasPrefix(message, AppCrashedMessage) || strings.HasPrefix(message, AppKeepsEndingMessage)
}

// Driver automates one context on one device. A session serializes calls.
type Driver interface {
	Capabilities(context.Context) (Capabilities, error)
	Observe(context.Context, ObserveOptions) (RawObservation, error)
	Execute(context.Context, ResolvedAction) (ActionResult, error)
	Screenshot(context.Context) (Image, error)
	Close(context.Context) error
}

// DeviceManager discovers, leases, starts and stops devices.
type DeviceManager interface {
	Discover(context.Context) ([]Device, error)
	Acquire(context.Context, Target) (Lease, error)
	Start(context.Context, StartOptions) (Device, error)
	Stop(context.Context, DeviceID) error
}

// AppManager manages an application on a device.
type AppManager interface {
	Install(context.Context, AppArtifact) error
	Launch(context.Context, AppID) error
	Terminate(context.Context, AppID) error
	Reset(context.Context, AppID) error
}

// Platform is a target platform (schema enum).
type Platform string

// Platforms.
const (
	Android   Platform = "android"
	AndroidTV Platform = "android-tv"
	IOS       Platform = "ios"
	TVOS      Platform = "tvos"
	Tizen     Platform = "tizen"
	WebOS     Platform = "webos"
)

// AllPlatforms returns every schema platform, in schema order. Each call returns a new slice.
func AllPlatforms() []Platform {
	return []Platform{Android, AndroidTV, IOS, TVOS, Tizen, WebOS}
}

// Valid reports whether p is a schema platform.
func (p Platform) Valid() bool {
	return slices.Contains(AllPlatforms(), p)
}

// DeviceID identifies a device (adb serial, simulator UDID, vendor device name).
type DeviceID string

// Device is a discovered device.
type Device struct {
	ID        DeviceID `json:"id"`
	Platform  Platform `json:"platform"`
	State     string   `json:"state"`               // platform state, e.g. "device", "unauthorized", "offline", "Booted"
	Name      string   `json:"name,omitempty"`      // AVD or simulator name when known
	Model     string   `json:"model,omitempty"`     // adb "model:"
	Product   string   `json:"product,omitempty"`   // adb "product:"
	Transport string   `json:"transport,omitempty"` // adb "transport_id:" or "usb:"
	Virtual   bool     `json:"virtual"`
	Worker    string   `json:"worker,omitempty"` // remote worker name, empty for local
}

// Target selects a device and an application for a session.
type Target struct {
	Name     string   // configuration target name
	Platform Platform // required
	Device   string   // exact device ID or virtual-device name
	App      AppID
	Start    bool // start the named virtual device if absent
}

// Lease is exclusive ownership of one device automation context.
type Lease struct {
	SessionID string
	Device    Device
	ExpiresAt time.Time
}

// StartOptions starts a virtual device.
type StartOptions struct {
	Name     string
	Platform Platform
	Headed   bool
	Timeout  time.Duration
}

// AppID is an application identifier (Android package, Apple bundle ID, TV app ID).
type AppID string

// AppArtifact is an installable application whose identity was inspected before transfer.
type AppArtifact struct {
	Path string
	ID   AppID
}

// ObserveOptions controls one observation. The zero value observes the current context the usual way.
type ObserveOptions struct {
	// NoIdleWait reads the tree without the platform's own wait for the UI to go idle (Android: UiAutomator's
	// waitForIdle). Callers that set it settle by comparing observations themselves.
	NoIdleWait bool
}
