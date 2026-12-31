// Package anet implements the two calls used by Pion stdnet. Android 11 limits
// netlink access. Use the public NDK API instead of linking private Go symbols.
package anet

/*
#include <ifaddrs.h>
#include <net/if.h>
#include <netinet/in.h>

static void *ipof(struct sockaddr *sa) {
 if (sa->sa_family == AF_INET) return &((struct sockaddr_in *)sa)->sin_addr;
 return &((struct sockaddr_in6 *)sa)->sin6_addr;
}
*/
import "C"
import "net"

func snapshot() ([]net.Interface, map[string][]net.Addr, error) {
	var first *C.struct_ifaddrs
	if rc, err := C.getifaddrs(&first); rc != 0 {
		return nil, nil, err
	}
	defer C.freeifaddrs(first)
	var list []net.Interface
	ips := make(map[string][]net.Addr)
	for p := first; p != nil; p = p.ifa_next {
		a := p.ifa_addr
		if a == nil || p.ifa_netmask == nil || a.sa_family != p.ifa_netmask.sa_family {
			continue
		}
		size := C.int(16)
		if a.sa_family == C.AF_INET {
			size = 4
		} else if a.sa_family != C.AF_INET6 {
			continue
		}
		name := C.GoString(p.ifa_name)
		if _, ok := ips[name]; !ok {
			var flags net.Flags
			if p.ifa_flags&C.IFF_UP != 0 {
				flags |= net.FlagUp
			}
			if p.ifa_flags&C.IFF_LOOPBACK != 0 {
				flags |= net.FlagLoopback
			}
			if p.ifa_flags&C.IFF_MULTICAST != 0 {
				flags |= net.FlagMulticast
			}
			list = append(list, net.Interface{Name: name, Index: int(C.if_nametoindex(p.ifa_name)), Flags: flags})
		}
		ips[name] = append(ips[name], &net.IPNet{IP: C.GoBytes(C.ipof(a), size), Mask: C.GoBytes(C.ipof(p.ifa_netmask), size)})
	}
	return list, ips, nil
}
func Interfaces() ([]net.Interface, error) { list, _, e := snapshot(); return list, e }
func InterfaceAddrsByInterface(i *net.Interface) ([]net.Addr, error) {
	_, ips, e := snapshot()
	return ips[i.Name], e
}
