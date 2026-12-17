package tinyuzgo

import "errors"

type suffix struct {
	Source    []byte
	End       []byte
	Sa        []int32
	R         []int32
	Lcp       []uint16
	ThreadNum uint
}

func newSuffix(source []byte, end []byte, maxLcp uint16, threadNum uint) (*suffix, error) {
	s := &suffix{Source: source, End: end, ThreadNum: threadNum}
	if err := s.init(maxLcp); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *suffix) size() int {
	return len(s.Source)
}

func rankCreate(n int32, sa []int32, r []int32) {
	for i := range n {
		r[sa[i]] = i
	}
}

func lcpCreate(t []byte, n int32, sa []int32, r []int32, lcp []uint16, maxLcp uint16) {
	if n > 0 {
		lcp[n-1] = 0
	}
	var h int32
	for i := range n {
		if r[i] == 0 {
			h = 0
			continue
		}
		j := sa[r[i]-1]
		for i+h < n && j+h < n && t[i+h] == t[j+h] {
			h++
		}
		lcp[r[i]-1] = uint16(min(h, int32(maxLcp)))
		if h > 0 {
			h--
		}
	}
}

func resize[T any](s []T, n int) []T {
	if n <= cap(s) {
		return s[:n]
	}
	return append(s, make([]T, n-len(s))...)
}

func (s *suffix) init(maxLcp uint16) error {
	size := s.size()
	if uint64(size) > 1<<31-1 {
		return errors.New("suffix exceeds int32 range")
	}
	s.Sa = resize(s.Sa, size)
	s.R = resize(s.R, size)
	s.Lcp = resize(s.Lcp, size)
	if size == 0 {
		return nil
	}
	sort(s.Source, s.Sa, 256)
	rankCreate(int32(size), s.Sa, s.R)
	lcpCreate(s.Source, int32(size), s.Sa, s.R, s.Lcp, maxLcp)
	return nil
}

func (s *suffix) reset() {
	s.R = nil
	s.Lcp = nil
	s.Sa = nil
}

func induce[T byte | int32](arr []T, order []int32, sa []int32, counts []int32, buckets []int32, b []bool) {
	for i := range sa {
		sa[i] = -1
	}
	var sum int32
	for c, count := range counts {
		sum += count
		buckets[c] = sum
	}
	for i := len(order) -1; i >= 0; i-- {
		j := order[i]
		c := arr[j]
		buckets[c]--
		sa[buckets[c]] = j
	}
	sum = 0
	for c, count := range counts {
		buckets[c] = sum
		sum += count
	}
	c := arr[len(arr)-1]
	sa[buckets[c]] = int32(len(arr) - 1)
	buckets[c]++
	for i := range len(arr) {
		j := sa[i] - 1
		if j >= 0 && !b[j] {
			c := arr[j]
			sa[buckets[c]] = j
			buckets[c]++
		}
	}
	sum = 0
	for c, count := range counts {
		sum += count
		buckets[c] = sum
	}
	for i := len(arr) - 1; i >= 0; i-- {
		j := sa[i] - 1
		if j >= 0 && b[j] {
			c := arr[j]
			buckets[c]--
			sa[buckets[c]] = j
		}
	}
}

func sort[T byte | int32](t []T, sa []int32, alphabet int) {
	n := len(t)
	if n == 0 {
		return
	}
	if n == 1 {
		sa[0] = 0
		return
	}
	b := make([]bool, n)
	for i := n - 2; i >= 0; i-- {
		b[i] = t[i] < t[i+1] || t[i] == t[i+1] && b[i+1]
	}
	counts := make([]int32, alphabet)
	for _, c := range t {
		counts[c]++
	}
	buckets := make([]int32, alphabet)
	lms := make([]int32, 0, n/2)
	for i := 1; i < n; i++ {
		if b[i] && !b[i-1] {
			lms = append(lms, int32(i))
		}
	}
	induce(t, lms, sa, counts, buckets, b)
	if len(lms) < 2 {
		return
	}
	lmsIndex := make([]int32, (n+1)/2)
	for i, p := range lms {
		lmsIndex[p/2] = int32(i)
	}
	reduced := make([]int32, len(lms))
	var name int32 = -1
	var prev int32 = -1
	for _, p := range sa {
		if p <= 0 || !b[p] || b[p-1] {
			continue
		}
		equal := prev >= 0
		if equal {
			for k := int32(0); ; k++ {
				c, d := prev+k, p+k
				if c >= int32(n) || d >= int32(n) {
					equal = c == int32(n) && d == int32(n)
					break
				}
				if t[c] != t[d] || b[c] != b[d] {
					equal = false
					break
				}
				if k > 0 {
					aLms := b[c] && !b[c-1]
					bLms := b[d] && !b[d-1]
					if aLms || bLms {
						equal = aLms && bLms
						break
					}
				}
			}
		}
		if !equal {
			name++
		}
		reduced[lmsIndex[p/2]] = name
		prev = p
	}
	order := make([]int32, len(lms))
	if int(name)+1 == len(lms) {
		for i, c := range reduced {
			order[c] = int32(i)
		}
	} else {
		sort(reduced, order, int(name)+1)
	}
	for i, p := range order {
		order[i] = lms[p]
	}
	induce(t, order, sa, counts, buckets, b)
}
