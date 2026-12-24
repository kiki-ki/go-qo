package ui

import "testing"

func TestNewScrollThumb_AllPositions(t *testing.T) {
	for visible := 1; visible <= 40; visible++ {
		for total := 0; total <= 200; total++ {
			prev := 0
			for offset := 0; offset <= max(0, total-visible); offset++ {
				thumb := newScrollThumb(visible, total, offset)
				if total <= visible {
					if thumb != (scrollThumb{}) {
						t.Fatalf("visible=%d total=%d: got %+v although everything fits", visible, total, thumb)
					}
					continue
				}
				gap := visible - thumb.size - thumb.start
				if thumb.size < 1 || thumb.start < prev || gap < 0 {
					t.Fatalf("visible=%d total=%d offset=%d: bad thumb %+v after start %d", visible, total, offset, thumb, prev)
				}
				prev = thumb.start
				if visible-thumb.size < 2 {
					continue
				}
				if (thumb.start == 0) != (offset == 0) || (gap == 0) != (offset == total-visible) {
					t.Fatalf("visible=%d total=%d offset=%d: thumb %+v touches the wrong end", visible, total, offset, thumb)
				}
			}
		}
	}
}
