package render

import (
	"bytes"
	"sort"
)

// codeRegion is a half-open byte range [start, end) covering one
// CommonMark code construct (fenced block or inline span). Used by
// Expand to skip shortcode-like patterns that the author wrote
// literally inside code.
type codeRegion struct {
	start, end int
}

// findCodeRegions returns sorted, non-overlapping byte ranges covering
// every fenced code block and inline code span in src. Inline spans
// inside fenced blocks are not separately reported — the fenced range
// already covers them.
//
// CommonMark conformance is approximate: fenced blocks must be on their
// own line (indent <= 3 spaces, fence char ` or ~ repeated >= 3 times,
// closer = same char, count >= opener, indent <= opener); inline spans
// pair runs of backticks of equal length, scanning left-to-right and
// stopping at fenced boundaries. Indented (4-space) code blocks are
// intentionally not detected — they are rare in practice and would
// require paragraph-context tracking.
func findCodeRegions(src []byte) []codeRegion {
	var regions []codeRegion

	// Pass 1: fenced code blocks (line-based).
	pos := 0
	for pos < len(src) {
		lineStart := pos
		lineEnd, nextLineStart := lineBounds(src, pos)
		fence, count, indent, ok := parseFenceOpen(src[lineStart:lineEnd])
		if !ok {
			pos = nextLineStart
			continue
		}
		// Find the closer.
		regionEnd := len(src)
		scan := nextLineStart
		for scan < len(src) {
			closeStart := scan
			closeLineEnd, nextScan := lineBounds(src, scan)
			if isFenceClose(src[closeStart:closeLineEnd], fence, count, indent) {
				regionEnd = nextScan
				scan = nextScan
				break
			}
			scan = nextScan
		}
		regions = append(regions, codeRegion{lineStart, regionEnd})
		pos = scan
		if scan == nextLineStart {
			// No closer found; consume to EOF.
			pos = len(src)
		}
	}

	// Pass 2: inline code spans, scanning bytes NOT inside any fenced
	// region. Pair runs of backticks of equal length, left-to-right.
	inline := findInlineCodeSpans(src, regions)
	regions = append(regions, inline...)

	sort.Slice(regions, func(i, j int) bool { return regions[i].start < regions[j].start })
	return regions
}

// inAnyRegion reports whether offset falls inside any region.
func inAnyRegion(offset int, regions []codeRegion) bool {
	// Linear scan; regions are sorted, so binary search would help if
	// page bodies grew large, but in practice N is small.
	for _, r := range regions {
		if offset < r.start {
			return false
		}
		if offset < r.end {
			return true
		}
	}
	return false
}

// lineBounds returns (lineEnd, nextLineStart) for the line beginning at
// pos. lineEnd is the index of the trailing \n (or len(src) at EOF).
// nextLineStart is the index of the first byte of the next line (or
// len(src) at EOF).
func lineBounds(src []byte, pos int) (lineEnd, nextLineStart int) {
	rel := bytes.IndexByte(src[pos:], '\n')
	if rel < 0 {
		return len(src), len(src)
	}
	lineEnd = pos + rel
	nextLineStart = lineEnd + 1
	return
}

// parseFenceOpen reports whether line is a CommonMark fenced-code
// opener and returns (fenceChar, runCount, indentSpaces, true) if so.
func parseFenceOpen(line []byte) (fence byte, count, indent int, ok bool) {
	indent = leadingSpaces(line)
	if indent > 3 {
		return 0, 0, 0, false
	}
	rest := line[indent:]
	if len(rest) == 0 {
		return 0, 0, 0, false
	}
	c := rest[0]
	if c != '`' && c != '~' {
		return 0, 0, 0, false
	}
	count = 0
	for count < len(rest) && rest[count] == c {
		count++
	}
	if count < 3 {
		return 0, 0, 0, false
	}
	// For backtick fences the info string must not contain a backtick.
	if c == '`' && bytes.IndexByte(rest[count:], '`') >= 0 {
		return 0, 0, 0, false
	}
	return c, count, indent, true
}

// isFenceClose reports whether line is a valid closer for a fence
// opened with the given (fenceChar, openCount, openIndent).
func isFenceClose(line []byte, fence byte, openCount, openIndent int) bool {
	indent := leadingSpaces(line)
	if indent > openIndent {
		// Closer indent must not exceed opener indent (per spec it can be
		// smaller; here we accept <= openIndent).
		// Actually CommonMark says <= 3 spaces and need not match the
		// opener's indent, so we allow any indent <= 3.
		if indent > 3 {
			return false
		}
	}
	rest := line[indent:]
	count := 0
	for count < len(rest) && rest[count] == fence {
		count++
	}
	if count < openCount {
		return false
	}
	// Trailing must be whitespace only (no info string on a closer).
	for _, b := range rest[count:] {
		if b != ' ' && b != '\t' {
			return false
		}
	}
	return true
}

// leadingSpaces returns the number of leading space (0x20) characters
// on line. Tabs are not counted as leading whitespace per CommonMark
// fence rules (which speak of "spaces of indent").
func leadingSpaces(line []byte) int {
	n := 0
	for n < len(line) && line[n] == ' ' {
		n++
	}
	return n
}

// findInlineCodeSpans walks src, pairing equal-length runs of backticks
// to identify inline code spans. Bytes inside any fenced region are
// skipped (they are already covered).
func findInlineCodeSpans(src []byte, fenced []codeRegion) []codeRegion {
	// Collect all backtick runs that are NOT inside a fenced region.
	type run struct {
		start, length int
	}
	var runs []run
	i := 0
	for i < len(src) {
		if inAnyRegion(i, fenced) {
			// Skip past this fenced region.
			region := regionAt(i, fenced)
			i = region.end
			continue
		}
		if src[i] != '`' {
			i++
			continue
		}
		start := i
		for i < len(src) && src[i] == '`' && !inAnyRegion(i, fenced) {
			i++
		}
		runs = append(runs, run{start: start, length: i - start})
	}

	// Pair runs left-to-right: each opener of length N searches forward
	// for the next run of equal length. Both are consumed.
	used := make([]bool, len(runs))
	var spans []codeRegion
	for j := 0; j < len(runs); j++ {
		if used[j] {
			continue
		}
		opener := runs[j]
		for k := j + 1; k < len(runs); k++ {
			if used[k] {
				continue
			}
			if runs[k].length == opener.length {
				closer := runs[k]
				spans = append(spans, codeRegion{
					start: opener.start,
					end:   closer.start + closer.length,
				})
				used[j] = true
				used[k] = true
				break
			}
		}
	}
	return spans
}

// regionAt returns the region containing offset, or a zero region if
// none. Caller should already have confirmed via inAnyRegion.
func regionAt(offset int, regions []codeRegion) codeRegion {
	for _, r := range regions {
		if offset >= r.start && offset < r.end {
			return r
		}
	}
	return codeRegion{}
}
