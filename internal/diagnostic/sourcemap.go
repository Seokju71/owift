package diagnostic

import "sort"

// SourceMapping links a generated Objective-C/C location back to its original .ow location.
type SourceMapping struct {
	GenFile string
	GenLine int
	GenCol  int

	SrcFile string
	SrcLine int
	SrcCol  int
	SrcLen  int

	Origin ErrorOrigin
}

// SourceMap is the in-memory single coordinate system for reverse-mapping Clang errors
// without emitting #line directives.
type SourceMap struct {
	byGenFile map[string][]SourceMapping
	sorted    map[string]bool
}

// NewSourceMap creates an empty SourceMap.
func NewSourceMap() *SourceMap {
	return &SourceMap{
		byGenFile: make(map[string][]SourceMapping),
		sorted:    make(map[string]bool),
	}
}

// Add records a generated-to-source mapping entry.
func (sm *SourceMap) Add(m SourceMapping) {
	sm.byGenFile[m.GenFile] = append(sm.byGenFile[m.GenFile], m)
	sm.sorted[m.GenFile] = false
}

func (sm *SourceMap) ensureSorted(genFile string) {
	if sm.sorted[genFile] {
		return
	}
	entries := sm.byGenFile[genFile]
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].GenLine != entries[j].GenLine {
			return entries[i].GenLine < entries[j].GenLine
		}
		return entries[i].GenCol < entries[j].GenCol
	})
	sm.byGenFile[genFile] = entries
	sm.sorted[genFile] = true
}

// Lookup finds the closest SourceMapping at or before (genLine, genCol) in genFile
// using binary search (sort.Search).
func (sm *SourceMap) Lookup(genFile string, genLine, genCol int) (SourceMapping, bool) {
	entries := sm.byGenFile[genFile]
	if len(entries) == 0 {
		return SourceMapping{}, false
	}
	sm.ensureSorted(genFile)

	// Find first index strictly greater than (genLine, genCol).
	idx := sort.Search(len(entries), func(i int) bool {
		e := entries[i]
		if e.GenLine != genLine {
			return e.GenLine > genLine
		}
		return e.GenCol > genCol
	})
	if idx == 0 {
		// Before first recorded mapping; if same line, return first entry.
		if entries[0].GenLine == genLine {
			return entries[0], true
		}
		return SourceMapping{}, false
	}
	return entries[idx-1], true
}
