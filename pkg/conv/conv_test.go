package conv

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPtrAndValue(t *testing.T) {
	pInt := Ptr(42)
	require.NotNil(t, pInt)
	assert.Equal(t, 42, *pInt)
	assert.Equal(t, 42, Value(pInt))
	assert.Equal(t, 42, ValueOr(pInt, 100))

	var nilInt *int
	assert.Equal(t, 0, Value(nilInt))
	assert.Equal(t, 99, ValueOr(nilInt, 99))

	pStr := Ptr("running")
	require.NotNil(t, pStr)
	assert.Equal(t, "running", Value(pStr))
	assert.Equal(t, "", Value[string](nil))
	assert.Equal(t, "default", ValueOr(nil, "default"))
}

func TestIntPtr(t *testing.T) {
	t.Run("nil pointer returns nil", func(t *testing.T) {
		var src *int
		assert.Nil(t, IntPtr[int32](src))
	})

	t.Run("int to int32 and back", func(t *testing.T) {
		src := Ptr(165)
		asInt32 := IntPtr[int32](src)
		require.NotNil(t, asInt32)
		assert.Equal(t, int32(165), *asInt32)

		backToInt := IntPtr[int](asInt32)
		require.NotNil(t, backToInt)
		assert.Equal(t, 165, *backToInt)
	})
}

func TestFloatPtr(t *testing.T) {
	assert.Nil(t, FloatPtr[float32]((*float64)(nil)))

	src := Ptr(42.5)
	asF32 := FloatPtr[float32](src)
	require.NotNil(t, asF32)
	assert.InDelta(t, float32(42.5), *asF32, 0.0001)
}

func TestIntSlice(t *testing.T) {
	t.Run("empty or nil slice returns nil", func(t *testing.T) {
		assert.Nil(t, IntSlice[int32]([]int(nil)))
		assert.Nil(t, IntSlice[int32]([]int{}))
	})

	t.Run("converts []int <-> []int32", func(t *testing.T) {
		in := []int{120, 340, 560, 0, 15}
		as32 := IntSlice[int32](in)
		assert.Equal(t, []int32{120, 340, 560, 0, 15}, as32)

		back := IntSlice[int](as32)
		assert.Equal(t, in, back)
	})
}
