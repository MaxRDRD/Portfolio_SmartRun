package conv

// Integer объединяет все целочисленные типы Go (включая производные типы)
type Integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

// Float объединяет типы с плавающей точкой Go
type Float interface {
	~float32 | ~float64
}

// Ptr возвращает указатель на копию переданного значения
func Ptr[T any](v T) *T {
	return &v
}

// Value безопасно разыменовывает указатель (возвращает zero-value типа T, если p == nil)
func Value[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

// ValueOr безопасно разыменовывает указатель или возвращает fallback, если p == nil
func ValueOr[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

// IntPtr безопасно конвертирует указатель одного целочисленного типа в другой (например, *int -> *int32)
func IntPtr[To, From Integer](v *From) *To {
	if v == nil {
		return nil
	}
	res := To(*v)
	return &res
}

// FloatPtr безопасно конвертирует указатель *float64 <-> *float32
func FloatPtr[To, From Float](v *From) *To {
	if v == nil {
		return nil
	}
	res := To(*v)
	return &res
}

// IntSlice конвертирует срез одного целочисленного типа в другой (например, []int -> []int32)
func IntSlice[To, From Integer](src []From) []To {
	if len(src) == 0 {
		return nil
	}
	dst := make([]To, len(src))
	for i, v := range src {
		dst[i] = To(v)
	}
	return dst
}
