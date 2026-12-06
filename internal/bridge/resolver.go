package bridge

import (
	"fmt"
	"strconv"
	"strings"
)

// ResolvedCall describes how an Owift call maps to a Cocoa Objective-C message send.
type ResolvedCall struct {
	ClassName     string
	Method        *MethodInfo
	Selector      string
	WrapNSError   bool
	VersionGuard  string // non-empty if method requires macOS > macOSMin
}

// ResolveMethod resolves a Cocoa method on className (walking superclasses) by base name and labels.
func (r *Registry) ResolveMethod(className, methodName string, argLabels []string, isClassCall bool) (*ResolvedCall, error) {
	candidateSel := buildSelector(methodName, argLabels)
	candidateErrSel := candidateSel + "error:"

	cur := className
	for cur != "" {
		cls, ok := r.Classes[cur]
		if !ok {
			break
		}
		// 1. Exact selector match
		if m, ok := cls.Methods[candidateSel]; ok && m.IsClassMethod == isClassCall {
			return r.makeResolved(cur, m), nil
		}
		// 2. NSError** throwing variant (trailing `error:` omitted in Owift call)
		if m, ok := cls.Methods[candidateErrSel]; ok && m.IsClassMethod == isClassCall && m.ThrowsNSError {
			return r.makeResolved(cur, m), nil
		}
		// 3. Fallback: match by first selector segment if argLabels match param labels
		for sel, m := range cls.Methods {
			if m.IsClassMethod != isClassCall {
				continue
			}
			if matchMethodByLabels(sel, methodName, argLabels, m) {
				return r.makeResolved(cur, m), nil
			}
		}
		cur = cls.Superclass
	}

	return nil, fmt.Errorf("Cocoa method %q (selector %q) not found on %s", methodName, candidateSel, className)
}

func (r *Registry) makeResolved(className string, m *MethodInfo) *ResolvedCall {
	rc := &ResolvedCall{
		ClassName:   className,
		Method:      m,
		Selector:    m.Selector,
		WrapNSError: m.ThrowsNSError,
	}
	if m.IntroducedIn != "" && r.MacOSMin != "" && CompareVersions(m.IntroducedIn, r.MacOSMin) > 0 {
		rc.VersionGuard = m.IntroducedIn
	}
	return rc
}

func buildSelector(methodName string, argLabels []string) string {
	if len(argLabels) == 0 {
		return methodName
	}
	var b strings.Builder
	b.WriteString(methodName)
	b.WriteByte(':')
	for i := 1; i < len(argLabels); i++ {
		if argLabels[i] != "" {
			b.WriteString(argLabels[i])
		}
		b.WriteByte(':')
	}
	return b.String()
}

func matchMethodByLabels(sel, methodName string, argLabels []string, m *MethodInfo) bool {
	if len(argLabels) != len(m.Params) {
		return false
	}
	firstSeg := sel
	if idx := strings.IndexByte(sel, ':'); idx >= 0 {
		firstSeg = sel[:idx]
	}
	if firstSeg != methodName {
		return false
	}
	for i, lbl := range argLabels {
		if lbl != "" && m.Params[i].Label != "" && lbl != m.Params[i].Label {
			return false
		}
	}
	return true
}

// CompareVersions compares dotted macOS version strings (e.g. "10.12" vs "10.9").
// Returns -1 if a < b, 0 if a == b, +1 if a > b.
func CompareVersions(a, b string) int {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			vb, _ = strconv.Atoi(pb[i])
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}
