//go:build windows

package ping

import "fmt"

// icmpEchoReply32 mirrors the documented ICMP_ECHO_REPLY32 layout — the
// struct Windows returns from IcmpSendEcho on 64-bit systems (a 32-bit-Data-
// pointer compatibility form, distinct from the native 64-bit
// ICMP_ECHO_REPLY). Field layout, offsets, and total size (28 bytes) are
// asserted against unsafe.Sizeof/Offsetof in icmpnative_windows_test.go, and
// were additionally verified empirically against real IcmpSendEcho replies
// during development (struct decode matched documented IP_STATUS values for
// both a timeout and, separately, ping.exe's own successful replies on the
// same host).
type icmpEchoReply32 struct {
	Address       uint32 // IPAddr — network-byte-order-in-memory scalar, see ipToLittleEndianScalar
	Status        uint32 // IP_STATUS
	RoundTripTime uint32
	DataSize      uint16
	Reserved      uint16
	DataPtr       uint32 // truncated PVOID — never dereferenced

	// IP_OPTION_INFORMATION, inline (not a nested Go struct, to keep the
	// offset assertions in the test file directly comparable to the
	// documented C field list).
	OptTTL            uint8
	OptTos            uint8
	OptFlags          uint8
	OptOptionsSize    uint8
	OptOptionsDataPtr uint32 // truncated PUCHAR — never dereferenced
}

// icmpEchoReply32Size is sizeof(icmpEchoReply32) — 28 bytes on every
// platform this ships to (no compiler-specific padding differences expected
// for this field set, but computed rather than hardcoded to stay correct if
// that ever changes).
const icmpEchoReply32Size = 28

// icmpOutcomeClass is the three-outcome classification of one echo
// (mem-reduction-plan.md Step 7): the exported Prober interface only reports
// success rates, so this distinction is handled entirely inside the native
// prober — conflating classInfra with classTargetFailure would turn API
// problems into fake outages.
type icmpOutcomeClass int

const (
	// classSuccess: a reply was received.
	classSuccess icmpOutcomeClass = iota
	// classTargetFailure: the network is telling us the target is unwell
	// (timeout, unreachable, TTL expired, ...) — counts against the target.
	classTargetFailure
	// classInfra: a buffer/parameter/API problem, or an unrecognized status
	// value — never counts against the target. Ambiguous evidence must not
	// push a healthy target toward DOWN.
	classInfra
)

// Documented IP_STATUS values (ipexport.h / ipmib.h) relevant to
// IcmpSendEcho. Every value this classifier might see is listed explicitly
// with a deliberate class; anything NOT in this table hits the default case
// in classifyICMPStatus, which resolves to classInfra — ambiguity always
// resolves in the target's favor, never a panic.
const (
	ipSuccess               = 0
	ipBufTooSmall           = 11001
	ipDestNetUnreachable    = 11002
	ipDestHostUnreachable   = 11003
	ipDestProtUnreachable   = 11004
	ipDestPortUnreachable   = 11005
	ipNoResources           = 11006
	ipBadOption             = 11007
	ipHwError               = 11008
	ipPacketTooBig          = 11009
	ipReqTimedOut           = 11010
	ipBadReq                = 11011
	ipBadRoute              = 11012
	ipTTLExpiredTransit     = 11013
	ipTTLExpiredReassem     = 11014
	ipParamProblem          = 11015
	ipSourceQuench          = 11016
	ipOptionTooBig          = 11017
	ipBadDestination        = 11018
	ipAddrDeleted           = 11019
	ipSpecMTUChange         = 11020
	ipMTUChange             = 11021
	ipUnload                = 11022
	ipAddrAdded             = 11023
	ipGeneralFailure        = 11050
	ipNegotiatingIPSec      = 11051
	ipInsufficientAddrInfo  = 11052
	ipInterfaceOutbound     = 11053 // wraps to a locally-generated error, not a target failure
	ipInterfaceNotConnected = 11056 // treated as infra: nothing the target can be blamed for
	ipPending               = 11255
)

// classifyICMPStatus maps a raw IP_STATUS value to its outcome class.
// Unknown/undocumented values fall through to the default classInfra case —
// ambiguous evidence must never push a healthy target toward DOWN.
func classifyICMPStatus(status uint32) icmpOutcomeClass {
	switch status {
	case ipSuccess:
		return classSuccess

	// Target-failure: the network is telling us the destination is unwell.
	case ipDestNetUnreachable, ipDestHostUnreachable, ipDestProtUnreachable,
		ipDestPortUnreachable, ipReqTimedOut, ipTTLExpiredTransit,
		ipTTLExpiredReassem, ipBadDestination, ipSourceQuench,
		ipPacketTooBig:
		return classTargetFailure

	// Infrastructure: buffer/parameter/API/local-stack problems — never the
	// target's fault.
	case ipBufTooSmall, ipNoResources, ipBadOption, ipHwError, ipBadReq,
		ipBadRoute, ipParamProblem, ipOptionTooBig, ipAddrDeleted,
		ipSpecMTUChange, ipMTUChange, ipUnload, ipAddrAdded,
		ipGeneralFailure, ipNegotiatingIPSec, ipInsufficientAddrInfo,
		ipInterfaceOutbound, ipInterfaceNotConnected, ipPending:
		return classInfra

	default:
		// Deliberately not a panic: an unrecognized/future IP_STATUS value
		// must resolve to "we don't know" (infra), never crash the prober
		// or silently count as a target failure.
		return classInfra
	}
}

func (c icmpOutcomeClass) String() string {
	switch c {
	case classSuccess:
		return "success"
	case classTargetFailure:
		return "target_failure"
	case classInfra:
		return "infra"
	default:
		return fmt.Sprintf("icmpOutcomeClass(%d)", int(c))
	}
}
