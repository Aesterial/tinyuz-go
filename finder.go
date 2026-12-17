package tinyuzgo

import (
	"encoding/binary"
	"math/bits"
)

const (
	bigMatchStep   = 1024 * 8
	shortMatchStep = 256
)

type group struct {
	eqEnd    int
	isCapped bool
	mask     [2]uint64
}

type finder struct {
	suffix             *suffix
	code               *code
	properties         CompressProperties
	dictPosition       []uint32
	matchLen           []uint16
	shortString        int
	groupCount         int
	groups             [MaxShortPositionCount]group
	groupHash          [ShortGroupHashSize]byte
	byteMask           [256][2]uint64
	byteMaskString     [256]int
	shortmatchLen      [MaxShortPositionCount]uint16
	stempLength        []uint32
	currentStempLength uint32
	minDictLengthBit   []uint32
	pairLast           []int32
	pairNext           int
}

func newFinder(buffer []byte, coder *code, props CompressProperties) (*finder, error) {
	f := &finder{
		code:        coder,
		properties:  props,
		shortString: -1,
		stempLength: make([]uint32, min(len(buffer), int(props.MaxSaveLength))+1),
	}
	if props.DictSize <= ShortPositionForLen+1 || len(buffer) <= ShortPositionForLen+1 {
		f.suffix = &suffix{Source: buffer, ThreadNum: props.ThreadNum}
		return f, nil
	}
	var err error
	f.suffix, err = newSuffix(buffer, nil, uint16(props.MaxSaveLength), props.ThreadNum)
	if err != nil {
		return nil, err
	}
	f.pairLast = make([]int32, 1<<16)
	for i := range f.pairLast {
		f.pairLast[i] = -1
	}
	f.init()
	return f, nil
}

func (f *finder) restore(size int) {
	for j := size; j > 0; {
		i := j - 1
		length := int(f.matchLen[i])
		if length > 0 {
			f.dictPosition[i-length+1] = f.dictPosition[i]
			f.matchLen[i-length+1] = uint16(length)
			j -= length
		} else {
			j--
		}
	}
}

func (f *finder) cost(current int) {
	size := len(f.suffix.Source) - current + 1
	cost := make([]uint32, size)
	f.matchLen = make([]uint16, size)
	f.dictPosition = make([]uint32, size)
	for i := range cost {
		cost[i], f.dictPosition[i] = NullConstValue, ^uint32(0)
	}
	cost[0], f.dictPosition[0] = 0, 0
	f.costByMatch(current, cost)
	f.suffix.reset()
	f.restore(size)
	if f.properties.NeedLiteralLine {
		f.costByLiteralLen(cost)
	}
}

func shl128(mask *[2]uint64, n int) {
	switch {
	case n == 0:
		return
	case n >= 128:
		mask[0], mask[1] = 0, 0
	case n >= 64:
		mask[1], mask[0] = mask[0]<<(n-64), 0
	default:
		mask[1] = (mask[1] << n) | (mask[0] >> (64 - n))
		mask[0] <<= n
	}
}

func setBit128(mask *[2]uint64, bit int) {
	mask[bit>>6] |= uint64(1) << (bit & 63)
}

// Compare a run in words, locating the first differing byte without alignment requirements.
func equalLen(a, b []byte, eqLen, maxEqLen int) int {
	for eqLen+8 <= maxEqLen {
		va := binary.LittleEndian.Uint64(a[eqLen:])
		vb := binary.LittleEndian.Uint64(b[eqLen:])
		if va != vb {
			return eqLen + bits.TrailingZeros64(va^vb)/8
		}
		eqLen += 8
	}
	for eqLen < maxEqLen && a[eqLen] == b[eqLen] {
		eqLen++
	}
	return eqLen
}

func (f *finder) alignByteMask(v byte, current int) {
	shl128(&f.byteMask[v], current-f.byteMaskString[v])
	f.byteMaskString[v] = current
}

func (f *finder) addGroup(eqEnd int, isCapped bool, position int) {
	hash := eqEnd & (ShortGroupHashSize - 1)
	i := int(f.groupHash[hash])
	if i < f.groupCount && f.groups[i].eqEnd == eqEnd && f.groups[i].isCapped == isCapped {
		setBit128(&f.groups[i].mask, position)
		return
	}
	for i = 0; i < f.groupCount; i++ {
		if f.groups[i].eqEnd == eqEnd && f.groups[i].isCapped == isCapped {
			setBit128(&f.groups[i].mask, position)
			f.groupHash[hash] = byte(i)
			return
		}
	}
	f.groupHash[hash] = byte(f.groupCount)
	g := &f.groups[f.groupCount]
	f.groupCount++
	*g = group{eqEnd: eqEnd, isCapped: isCapped}
	setBit128(&g.mask, position)
}

func (f *finder) refreshByteMasks(current, shortCount int) {
	src := f.suffix.Source
	if f.shortString+1 != current {
		f.groupCount = 0
		clear(f.byteMask[:])
		clear(f.groupHash[:])
		for v := range f.byteMaskString {
			f.byteMaskString[v] = current
		}
		for position := 0; position < shortCount; position++ {
			setBit128(&f.byteMask[src[current-1-position]], position)
		}
	} else {
		v := src[current-1]
		f.alignByteMask(v, current)
		f.byteMask[v][0] |= 1
	}
	f.shortString = current
}

func (f *finder) activeGroups(current int) (active [2]uint64) {
	src := f.suffix.Source
	maxSaveLength := int(f.properties.MaxSaveLength)
	count := 0
	var capped [2]uint64
	cappedEnd := 0
	for i := 0; i < f.groupCount; i++ {
		g := f.groups[i]
		if g.eqEnd <= current {
			continue
		}
		if g.isCapped {
			capped, cappedEnd = g.mask, g.eqEnd
			continue
		}
		active[0] |= g.mask[0]
		active[1] |= g.mask[1]
		f.groupHash[g.eqEnd&(ShortGroupHashSize-1)] = byte(count)
		f.groups[count] = g
		count++
	}
	f.groupCount = count
	for w := 0; w < 2; w++ {
		for capped[w] != 0 {
			position := w*64 + bits.TrailingZeros64(capped[w])
			capped[w] &= capped[w] - 1
			isEq := cappedEnd < len(src) && src[cappedEnd] == src[cappedEnd-1-position]
			eqEnd := cappedEnd
			if isEq {
				eqEnd++
			}
			f.addGroup(eqEnd, isEq && eqEnd-current >= maxSaveLength, position)
			setBit128(&active, position)
		}
	}
	return active
}

func (f *finder) bigGroupPosition(current int) int {
	maxSaveLength := int(f.properties.MaxSaveLength)
	bigPosition := -1
	for i := 0; i < f.groupCount; i++ {
		g := &f.groups[i]
		eqLen := min(g.eqEnd-current, maxSaveLength)
		if eqLen >= bigMatchStep {
			position := bits.Len64(g.mask[0]) - 1
			if g.mask[1] != 0 {
				position = 64 + bits.Len64(g.mask[1]) - 1
			}
			bigPosition = max(position, bigPosition)
		}
	}
	return bigPosition
}

func (f *finder) addFreshGroups(current, shortCount, bigPosition int, active [2]uint64) int {
	src := f.suffix.Source
	maxSaveLength := int(f.properties.MaxSaveLength)
	currentByte := src[current]
	f.alignByteMask(currentByte, current)
	fresh := [2]uint64{f.byteMask[currentByte][0] &^ active[0], f.byteMask[currentByte][1] &^ active[1]}
	if shortCount < 64 {
		fresh[0] &= (uint64(1) << shortCount) - 1
		fresh[1] = 0
	} else {
		fresh[1] &= (uint64(1) << (shortCount - 64)) - 1
	}
	maxEqLen := min(len(src)-current, maxSaveLength)
	if maxEqLen < MinDictMatchLen {
		return bigPosition
	}
	nextByte := src[current+1]
	mask := f.byteMask[nextByte]
	shl128(&mask, current+1-f.byteMaskString[nextByte])
	if currentByte == nextByte {
		mask[0] |= 1
	}
	fresh[0] &= mask[0]
	fresh[1] &= mask[1]
	for w := 1; w >= 0; w-- {
		for fresh[w] != 0 {
			position := w*64 + bits.Len64(fresh[w]) - 1
			fresh[w] &^= uint64(1) << (position & 63)
			if position < bigPosition {
				return bigPosition
			}
			eqLen := equalLen(src[current:], src[current-position-1:], 2, maxEqLen)
			f.addGroup(current+eqLen, eqLen >= maxSaveLength, position)
			if eqLen >= bigMatchStep {
				return position
			}
		}
	}
	return bigPosition
}

// Return the smallest dictionary position of each run, with its length in shortmatchLen.
func (f *finder) updateShortMatch(current, shortPosition int) [2]uint64 {
	shortCount := shortPosition + 1
	f.refreshByteMasks(current, shortCount)
	active := f.activeGroups(current)
	bigPosition := f.bigGroupPosition(current)
	bigPosition = f.addFreshGroups(current, shortCount, bigPosition, active)
	maxSaveLength := int(f.properties.MaxSaveLength)
	var result [2]uint64
	if bigPosition >= 0 {
		f.shortString = -1
	}
	for i := 0; i < f.groupCount; i++ {
		g := &f.groups[i]
		eqLen := min(g.eqEnd-current, maxSaveLength)
		if eqLen < MinDictMatchLen {
			continue
		}
		mask := g.mask
		if bigPosition > 0 {
			if bigPosition >= 64 {
				mask[0] = 0
				mask[1] &^= (uint64(1) << (bigPosition - 64)) - 1
			} else {
				mask[0] &^= (uint64(1) << bigPosition) - 1
			}
		}
		if mask[0]|mask[1] == 0 {
			continue
		}
		position := bits.TrailingZeros64(mask[0])
		if mask[0] == 0 {
			position = 64 + bits.TrailingZeros64(mask[1])
		}
		setBit128(&result, position)
		f.shortmatchLen[position] = uint16(eqLen)
	}
	return result
}

func (f *finder) init() {
	f.minDictLengthBit = make([]uint32, min(bigMatchStep, len(f.stempLength)))
	for length := MinDictMatchLen; length < len(f.minDictLengthBit); length++ {
		bitNear := f.code.DictLenBit(uint(length), 0, false)
		bitFar := f.code.DictLenBit(uint(length), BigPositionForLength, false)
		f.minDictLengthBit[length] = uint32(min(bitNear, bitFar))
	}
}

func (f *finder) matchedAt(isSamePos bool, position uint, matchLength, index, hasData int, maxMatchLen *int, cost []uint32) bool {
	positionCost := f.code.DictPositionBit(position, uint(hasData), isSamePos)
	baseCost := uint(cost[index-1]) + positionCost
	for length := matchLength; length >= MinDictMatchLen; length-- {
		dictCost := baseCost + f.code.DictLenBit(uint(length), position, isSamePos)
		next := index + length - 1
		nextCost := uint(cost[next])
		if dictCost <= nextCost {
			cost[next] = uint32(dictCost)
			f.matchLen[next] = uint16(length)
			f.dictPosition[next] = uint32(position)
		} else if dictCost > nextCost+4 {
			break
		}
	}
	*maxMatchLen = max(matchLength, *maxMatchLen)
	return matchLength >= bigMatchStep
}

func (f *finder) costShortMatch(current, index, shortPosition, hasData int, maxMatchLen *int, cost []uint32) bool {
	matchMask := f.updateShortMatch(current, shortPosition)
	if matchMask[0]|matchMask[1] == 0 {
		return false
	}
	f.currentStempLength++
	if f.currentStempLength == 0 {
		clear(f.stempLength)
		f.currentStempLength = 1
	}
	baseCost := uint(cost[index-1]) + f.code.DictPositionBit(uint(shortPosition), uint(hasData), false)
	maxEqLen := 0
	for w := 0; w < 2; w++ {
		for matchMask[w] != 0 {
			position := w*64 + bits.TrailingZeros64(matchMask[w])
			matchMask[w] &= matchMask[w] - 1
			matchLength := int(f.shortmatchLen[position])
			maxEqLen = max(matchLength, maxEqLen)
			for length := matchLength; length >= MinDictMatchLen; length-- {
				if f.stempLength[length] == f.currentStempLength {
					break
				}
				f.stempLength[length] = f.currentStempLength
				dictCost := baseCost + f.code.DictLenBit(uint(length), uint(position), false)
				next := index + length - 1
				nextCost := uint(cost[next])
				if dictCost <= nextCost {
					cost[next], f.matchLen[next], f.dictPosition[next] = uint32(dictCost), uint16(length), uint32(position)
				} else if dictCost > nextCost+4 {
					break
				}
			}
		}
	}
	*maxMatchLen = max(maxEqLen, *maxMatchLen)
	return maxEqLen >= shortMatchStep
}

func (f *finder) hasLongPair(current, shortPosition, maxPosition int) bool {
	src := f.suffix.Source
	if current+1 >= len(src) {
		return false
	}
	for ; f.pairNext < current-shortPosition-1; f.pairNext++ {
		i := f.pairNext
		f.pairLast[uint(src[i])|(uint(src[i+1])<<8)] = int32(i)
	}
	lastPosition := int(f.pairLast[uint(src[current])|(uint(src[current+1])<<8)])
	return lastPosition >= 0 && current-lastPosition-1 <= maxPosition
}

func (f *finder) costMatch(current, index int, maxMatchLen *int, cost []uint32) {
	if current <= 0 {
		return
	}
	previousPosition := uint(f.dictPosition[index-1])
	hasData := 0
	if f.matchLen[index-1] == 0 && index > 1 {
		hasData = 1
	}
	if hasData != 0 {
		matchedString := current - int(previousPosition+1)
		src := f.suffix.Source
		matchLength := equalLen(src[current:], src[matchedString:], 0, min(len(src)-current, int(f.properties.MaxSaveLength)))
		if matchLength >= MinDictMatchLen && f.matchedAt(true, previousPosition, matchLength, index, hasData, maxMatchLen, cost) {
			return
		}
	}
	maxPosition := min(int(f.properties.DictSize)-1, current-1)
	shortPosition := min(maxPosition, ShortPositionForLen)
	if f.costShortMatch(current, index, shortPosition, hasData, maxMatchLen, cost) || maxPosition <= ShortPositionForLen {
		return
	}
	if !f.hasLongPair(current, shortPosition, maxPosition) {
		return
	}
	sa := f.suffix.Sa
	rank := int(f.suffix.R[current])
	left := rank - 1
	right := rank + 1
	end := len(f.suffix.Source)
	lcp := f.suffix.Lcp
	minPosCost := uint(cost[index-1]) + f.code.DictPositionBit(uint(shortPosition+1), uint(hasData), false)
	noGainLen := MinDictMatchLen
	foundGain := false
	matchCountLimit := 1024 * 2
	for matchCountLimit > 0 {
		matchLength := 0
		position := ^uint(0)
		if left >= 0 {
			matchLength = int(lcp[left])
			position = uint(current - int(sa[left]) - 1)
		}
		if right < end {
			rightLength := int(lcp[right-1])
			if rightLength < matchLength {
				left--
			} else {
				currentPosition := uint(current - int(sa[right]) - 1)
				right++
				if rightLength > matchLength {
					matchLength, position = rightLength, currentPosition
				} else {
					position = min(position, currentPosition)
					left--
				}
			}
		} else {
			left--
		}
		if matchLength < MinDictMatchLen {
			return
		}
		if matchLength < bigMatchStep {
			if matchLength < noGainLen {
				return
			}
			if !foundGain {
				for ; noGainLen <= matchLength; noGainLen++ {
					if minPosCost+uint(f.minDictLengthBit[noGainLen]) <= uint(cost[index+noGainLen-1]) {
						foundGain = true
						break
					}
				}
				if !foundGain {
					return
				}
			}
		}
		for left >= 0 && int(lcp[left]) >= matchLength {
			position = min(position, uint(current-int(sa[left])-1))
			matchCountLimit--
			if matchCountLimit < 0 {
				break
			}
			left--
		}
		for right < end && int(lcp[right-1]) >= matchLength {
			position = min(position, uint(current-int(sa[right])-1))
			matchCountLimit--
			if matchCountLimit < 0 {
				break
			}
			right++
		}
		if uint(shortPosition) < position && position <= uint(maxPosition) && f.matchedAt(false, position, matchLength, index, hasData, maxMatchLen, cost) {
			return
		}
	}
}

func (f *finder) costByMatch(start int, cost []uint32) {
	literalLength := 0
	for i := 1; i < len(cost); {
		if f.matchLen[i-1] > 0 {
			literalLength = 1
		} else {
			literalLength++
		}
		literalCost := uint(cost[i-literalLength]) + f.code.DataBit(uint(literalLength))
		if literalCost < uint(cost[i]) {
			cost[i] = uint32(literalCost)
			f.matchLen[i] = 0
			f.dictPosition[i] = f.dictPosition[i-literalLength]
		}
		current := start + i - 1
		maxMatchLen := MinDictMatchLen
		f.costMatch(current, i, &maxMatchLen, cost)
		if maxMatchLen < bigMatchStep {
			i++
		} else {
			i += maxMatchLen
		}
	}
}

func (f *finder) costByLiteralLen(cost []uint32) {
	// Estimate the savings from replacing consecutive matches with a literal line.
	literalStart := 1
	clearedEnd := 0
	bestGain := uint(0)
	for i := literalStart; i < len(cost); {
		length := int(f.matchLen[i])
		if length == 0 {
			i++
			continue
		}
		currentPosition := f.dictPosition[i]
		nextPosition := currentPosition - 1
		j := i + length
		for j < len(cost) {
			if f.matchLen[j] > 0 {
				nextPosition = f.dictPosition[j]
				break
			}
			j++
		}
		if currentPosition == nextPosition {
			i = j
			continue
		}
		i += length - 1
		literalLength := i - literalStart + 1
		literalCost := uint(cost[literalStart-1]) + f.code.DataBit(uint(literalLength))
		if literalCost+bestGain < uint(cost[i]) {
			clear(f.matchLen[clearedEnd+1 : i+1])
			clearedEnd = i
			bestGain = uint(cost[i]) - literalCost
		} else if literalCost+bestGain >= uint(cost[i])+MinLiteralLen {
			literalStart = i + 1
			clearedEnd = i
			bestGain = 0
		}
		i++
	}
}

func (f *finder) match(current int) (matched, length int, ok bool) {
	if len(f.matchLen) == 0 {
		f.cost(current)
	}
	index := len(f.matchLen) - (len(f.suffix.Source) - current)
	if f.matchLen[index] > 0 {
		return current - int(f.dictPosition[index]) - 1, int(f.matchLen[index]), true
	}
	return 0, 0, false
}