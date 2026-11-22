package host

const (
	newStyleFlag       = 1 << 23
	oldStyleCodeMask   = newStyleFlag - 1
	oldStyleFirstCode  = 0x0002
	oldStyleLastCode   = 0x0015
	oldStyleProcessor  = "BCM2835"
	processorShift     = 12
	processorFieldMask = 0xF
)

var processors = [...]string{"BCM2835", "BCM2836", "BCM2837", "BCM2711", "BCM2712"}

func processor(code uint32) string {
	if code&newStyleFlag == 0 {
		sequence := code & oldStyleCodeMask
		if sequence >= oldStyleFirstCode && sequence <= oldStyleLastCode {
			return oldStyleProcessor
		}
		return ""
	}
	index := code >> processorShift & processorFieldMask
	if int(index) < len(processors) {
		return processors[index]
	}
	return ""
}
