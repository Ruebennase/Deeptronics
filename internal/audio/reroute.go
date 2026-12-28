package audio

/*
#include <stdint.h>

// miniaudio tells about device changes through a "notification" callback
// that malgo doesn't pass on to Go, so this little C function receives
// it. It only counts reroutes (the system switched to another input or
// output device, e.g. a headset was unplugged) in an atomic counter;
// the audio callback compares that counter and mutes.
//
// The struct mirrors the start of miniaudio's ma_device_notification:
// a device pointer, then the type enum, where rerouted is 2.
typedef struct { void* pDevice; int type; } mkNotification;

static uint32_t mkReroutes;

static void mkOnNotification(const mkNotification* n) {
	if (n->type == 2) __atomic_add_fetch(&mkReroutes, 1, __ATOMIC_SEQ_CST);
}
static void* mkNotificationProc(void) { return (void*)mkOnNotification; }
static uint32_t* mkReroutesPtr(void) { return &mkReroutes; }
static void mkBumpReroutes(void) { __atomic_add_fetch(&mkReroutes, 1, __ATOMIC_SEQ_CST); }
*/
import "C"

import (
	"sync/atomic"
	"unsafe"
)

// notificationProc is the C callback, for malgo's DeviceConfig.
func notificationProc() *[0]byte { return (*[0]byte)(C.mkNotificationProc()) }

// reroutes points at the C counter: read with atomic loads, no cgo call
// (it lives in C memory, so the Go garbage collector doesn't mind).
var reroutes = (*uint32)(unsafe.Pointer(C.mkReroutesPtr()))

func rerouteCount() uint32 { return atomic.LoadUint32(reroutes) }

// simulateReroute acts as if the system had switched devices (tests).
func simulateReroute() { C.mkBumpReroutes() }
