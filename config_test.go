package hocon

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"
)

func TestGetRoot(t *testing.T) {
	root := Object{"a": Object{"b": String("c")}, "d": Array{}}
	config := &Config{root}

	t.Run("get root value", func(t *testing.T) {
		got := config.GetRoot()
		assertDeepEqual(t, got, root)
	})
}

func TestGetObject(t *testing.T) {
	config := &Config{Object{"a": Object{"b": String("c")}, "d": Array{}}}

	t.Run("get object", func(t *testing.T) {
		got := config.GetObject("a")
		assertDeepEqual(t, got, Object{"b": String("c")})
	})

	t.Run("return nil for a non-existing object", func(t *testing.T) {
		got := config.GetObject("e")
		if got != nil {
			t.Errorf("expected: nil, got: %v", got)
		}
	})

	t.Run("panic if non-object type is requested as Object", func(t *testing.T) {
		assertPanic(t, func() { config.GetObject("d") })
	})
}

func TestGetConfig(t *testing.T) {
	nestedConfig := &Config{Object{"b": String("c"), "d": Array{}}}
	config := &Config{Object{"a": nestedConfig.root}}

	t.Run("get nested config", func(t *testing.T) {
		got := config.GetConfig("a")
		assertDeepEqual(t, got, nestedConfig)
	})

	t.Run("return nil for non existing config", func(t *testing.T) {
		got := config.GetConfig("b")
		if got != nil {
			t.Errorf("expected: nil, got: %v", got)
		}
	})
}

func TestGetStringMap(t *testing.T) {
	config := &Config{Object{"a": Object{"b": Int(1)}}}
	got := config.GetStringMap("a")
	assertDeepEqual(t, got, map[string]Value{"b": Int(1)})
}

func TestGetStringMapString(t *testing.T) {
	config := &Config{Object{"a": Object{"b": String("c"), "e": Int(1)}, "d": Array{}}}

	t.Run("get object as map[string]string", func(t *testing.T) {
		got := config.GetStringMapString("a")
		assertDeepEqual(t, got, map[string]string{"b": "c", "e": "1"})
	})

	t.Run("return nil for a non-existing string map", func(t *testing.T) {
		got := config.GetStringMapString("f")
		if got != nil {
			t.Errorf("expected: nil, got: %v", got)
		}
	})

	t.Run("return the raw string values without adding quotes", func(t *testing.T) {
		conf, err := ParseString(`a = { b = "x y", c = 1 }`)
		assertNoError(t, err)
		assertDeepEqual(t, conf.GetStringMapString("a"), map[string]string{"b": "x y", "c": "1"})
	})
}

func TestGetArray(t *testing.T) {
	config := &Config{Object{"a": Array{Int(1), Int(2)}, "b": Object{"c": String("d")}}}

	t.Run("get array", func(t *testing.T) {
		got := config.GetArray("a")
		assertDeepEqual(t, got, Array{Int(1), Int(2)})
	})

	t.Run("return nil for a non-existing array", func(t *testing.T) {
		got := config.GetArray("e")
		if got != nil {
			t.Errorf("expected: nil, got: %v", got)
		}
	})

	t.Run("panic if non-array type is requested as Array", func(t *testing.T) {
		assertPanic(t, func() { config.GetArray("b") })
	})
}

func TestGetIntSlice(t *testing.T) {
	config := &Config{Object{"a": Array{Int(1), Int(2)}, "b": Array{String("c"), Int(1)}}}

	t.Run("get array as int slice", func(t *testing.T) {
		got := config.GetIntSlice("a")
		assertDeepEqual(t, got, []int{1, 2})
	})

	t.Run("return nil for a non-existing int slice", func(t *testing.T) {
		got := config.GetIntSlice("e")
		if got != nil {
			t.Errorf("expected: nil, got: %v", got)
		}
	})

	t.Run("panic if there is a non-int element in the requested array", func(t *testing.T) {
		assertPanic(t, func() { config.GetIntSlice("b") })
	})
}

func TestGetStringSlice(t *testing.T) {
	config := &Config{Object{"a": Array{String("a"), String("b")}, "b": Array{Int(1), String("c")}}}

	t.Run("get array as string slice", func(t *testing.T) {
		got := config.GetStringSlice("a")
		assertDeepEqual(t, got, []string{"a", "b"})
	})

	t.Run("return nil for a non-existing string slice", func(t *testing.T) {
		got := config.GetStringSlice("e")
		if got != nil {
			t.Errorf("expected: nil, got: %v", got)
		}
	})

	t.Run("use string representations of non-string elements and return string slice", func(t *testing.T) {
		got := config.GetStringSlice("b")
		assertDeepEqual(t, got, []string{"1", "c"})
	})

	t.Run("return the raw strings without adding quotes", func(t *testing.T) {
		conf, err := ParseString(`a = ["x y", "http://z"]`)
		assertNoError(t, err)
		assertDeepEqual(t, conf.GetStringSlice("a"), []string{"x y", "http://z"})
	})
}

func TestGetString(t *testing.T) {
	config := &Config{Object{"a": String("b"), "c": Int(2)}}

	t.Run("get string", func(t *testing.T) {
		assertEquals(t, config.GetString("a"), "b")
	})

	t.Run("return zero value(empty string) for a non-existing string", func(t *testing.T) {
		assertEquals(t, config.GetString("d"), "")
	})

	t.Run("convert to string and return the value if it is not a string", func(t *testing.T) {
		assertEquals(t, config.GetString("c"), "2")
	})

	t.Run("return the quoted strings without adding extra quotes", func(t *testing.T) {
		conf, err := ParseString(`url = "https://example.com/path?q=1"`)
		assertNoError(t, err)
		assertEquals(t, conf.GetString("url"), "https://example.com/path?q=1")
	})

	t.Run("return the unquoted strings containing special characters without adding quotes", func(t *testing.T) {
		conf, err := ParseString("name = foo-bar")
		assertNoError(t, err)
		assertEquals(t, conf.GetString("name"), "foo-bar")
	})

	t.Run("keep the hocon quoting in the rendered configuration while returning the raw string", func(t *testing.T) {
		conf, err := ParseString(`greeting = "hello world"`)
		assertNoError(t, err)
		assertEquals(t, conf.GetString("greeting"), "hello world")
		assertEquals(t, conf.String(), `{greeting:"hello world"}`)
	})

	t.Run("return the flattened string of a string value concatenation", func(t *testing.T) {
		conf, err := ParseString(`greeting = "hello" "world"`)
		assertNoError(t, err)
		assertEquals(t, conf.GetString("greeting"), "hello world")
	})

	t.Run("return the flattened string of a concatenation with substitutions", func(t *testing.T) {
		conf, err := ParseString("host = localhost\nurl = \"https://\"${host}\"/api\"")
		assertNoError(t, err)
		assertEquals(t, conf.GetString("url"), "https://localhost/api")
	})

	t.Run("return the flattened strings of a config that is not resolved", func(t *testing.T) {
		conf, err := ParseStringUnresolved(`a = "b" c 1.10, d = [x y], e { f = x y }`)
		assertNoError(t, err)
		assertEquals(t, conf.GetString("a"), "b c 1.10")
		assertDeepEqual(t, conf.GetStringSlice("d"), []string{"x y"})
		assertDeepEqual(t, conf.GetStringMapString("e"), map[string]string{"f": "x y"})
	})
}

func TestGetInt(t *testing.T) {
	config := &Config{Object{"a": String("aa"), "b": String("3"), "c": Int(2), "d": Array{Int(5)}}}

	t.Run("get int", func(t *testing.T) {
		assertEquals(t, config.GetInt("c"), 2)
	})

	t.Run("return zero for a non-existing int", func(t *testing.T) {
		assertEquals(t, config.GetInt("e"), 0)
	})

	t.Run("convert to int and return if the value is a string that can be converted to int", func(t *testing.T) {
		assertEquals(t, config.GetInt("b"), 3)
	})

	t.Run("panic if the value is a string that can not be converted to int", func(t *testing.T) {
		assertPanic(t, func() { config.GetInt("a") })
	})

	t.Run("panic if the value is not an int or a string", func(t *testing.T) {
		assertPanic(t, func() { config.GetInt("d") })
	})
}

func TestGetFloat32(t *testing.T) {
	config := &Config{Object{"a": String("aa"), "b": String("3.2"), "c": Float32(2.4), "d": Array{Int(5)}, "e": Float64(2.5)}}

	t.Run("get float32", func(t *testing.T) {
		assertEquals(t, config.GetFloat32("c"), float32(2.4))
	})

	t.Run("convert to float32 and return if the value is float64", func(t *testing.T) {
		assertEquals(t, config.GetFloat32("e"), float32(2.5))
	})

	t.Run("return float32(0.0) for a non-existing float32", func(t *testing.T) {
		assertEquals(t, config.GetFloat32("z"), float32(0.0))
	})

	t.Run("convert to float32 and return if the value is a string that can be converted to float32", func(t *testing.T) {
		assertEquals(t, config.GetFloat32("b"), float32(3.2))
	})

	t.Run("panic if the value is a string that can not be converted to float32", func(t *testing.T) {
		assertPanic(t, func() { config.GetFloat32("a") })
	})

	t.Run("panic if the value is not a float32 or a string", func(t *testing.T) {
		assertPanic(t, func() { config.GetFloat32("d") })
	})
}

func TestGetFloat64(t *testing.T) {
	config := &Config{Object{"a": String("aa"), "b": String("3.2"), "c": Float32(2.4), "d": Array{Int(5)}, "e": Float64(2.5)}}

	t.Run("get float64", func(t *testing.T) {
		assertEquals(t, config.GetFloat64("e"), 2.5)
	})

	t.Run("convert to float64 and return if the value is float32", func(t *testing.T) {
		assertEquals(t, config.GetFloat64("c"), float64(float32(2.4)))
	})

	t.Run("return float64(0.0) for a non-existing float64", func(t *testing.T) {
		assertEquals(t, config.GetFloat64("z"), 0.0)
	})

	t.Run("convert to float64 and return if the value is a string that can be converted to float64", func(t *testing.T) {
		assertEquals(t, config.GetFloat64("b"), 3.2)
	})

	t.Run("panic if the value is a string that can not be converted to float64", func(t *testing.T) {
		assertPanic(t, func() { config.GetFloat64("a") })
	})

	t.Run("panic if the value is not a float64 or a string", func(t *testing.T) {
		assertPanic(t, func() { config.GetFloat64("d") })
	})
}

func TestGetBoolean(t *testing.T) {
	config := &Config{Object{
		"a": Boolean(true),
		"b": Boolean(false),
		"c": String("true"),
		"d": String("yes"),
		"e": String("on"),
		"f": String("false"),
		"g": String("no"),
		"h": String("off"),
		"i": String("aa"),
		"j": Array{Int(5)},
	}}

	t.Run("return zero value(false) for a non-existing boolean", func(t *testing.T) {
		assertEquals(t, config.GetBoolean("z"), false)
	})

	t.Run("panic if the value is a string that can not be converted to boolean", func(t *testing.T) {
		assertPanic(t, func() { config.GetBoolean("i") })
	})

	t.Run("panic if the value is not a boolean or string", func(t *testing.T) {
		assertPanic(t, func() { config.GetBoolean("j") })
	})

	var booleanTestCases = []struct {
		path     string
		expected bool
	}{
		{"a", true},
		{"b", false},
		{"c", true},
		{"d", true},
		{"e", true},
		{"f", false},
		{"g", false},
		{"h", false},
	}

	for _, tc := range booleanTestCases {
		t.Run(tc.path, func(t *testing.T) {
			assertEquals(t, config.GetBoolean(tc.path), tc.expected)
		})
	}
}

func TestGetDuration(t *testing.T) {
	config := &Config{Object{"a": Duration(5 * time.Second), "b": String("bb")}}

	t.Run("get Duration at the given path", func(t *testing.T) {
		got := config.GetDuration("a")
		assertEquals(t, got.String(), Duration(5*time.Second).String())
	})

	t.Run("return zero for non-existing duration", func(t *testing.T) {
		got := config.GetDuration("c")
		assertEquals(t, got.String(), Duration(0).String())
	})

	t.Run("panic if the value is not a duration", func(t *testing.T) {
		assertPanic(t, func() { config.GetDuration("b") })
	})
}

func TestHasPath(t *testing.T) {
	config := &Config{Object{"a": Int(1), "b": Object{"c": String("d")}}}

	t.Run("return true if a value exists at the given path", func(t *testing.T) {
		assertEquals(t, config.HasPath("b.c"), true)
	})

	t.Run("return false if no value exists at the given path", func(t *testing.T) {
		assertEquals(t, config.HasPath("b.e"), false)
	})

	t.Run("return false if the path traverses through a non-object value", func(t *testing.T) {
		assertEquals(t, config.HasPath("a.b"), false)
	})
}

func TestGetObjectE(t *testing.T) {
	config := &Config{Object{"a": Object{"b": Int(1)}, "c": Int(2)}}

	t.Run("get object", func(t *testing.T) {
		got, err := config.GetObjectE("a")
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"b": Int(1)})
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetObjectE("d")
		assertPathNotFoundError(t, err)
		assertNil(t, got)
	})

	t.Run("return an error if the value is not an object", func(t *testing.T) {
		got, err := config.GetObjectE("c")
		assertError(t, err, errors.New("cannot parse value: 2 to Object!"))
		assertNil(t, got)
	})
}

func TestGetConfigE(t *testing.T) {
	config := &Config{Object{"a": Object{"b": Int(1)}, "c": Int(2)}}

	t.Run("get config", func(t *testing.T) {
		got, err := config.GetConfigE("a")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"b": Int(1)}})
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetConfigE("d")
		assertPathNotFoundError(t, err)
		assertNil(t, got)
	})

	t.Run("return an error if the value is not an object", func(t *testing.T) {
		got, err := config.GetConfigE("c")
		assertError(t, err, errors.New("cannot parse value: 2 to Object!"))
		assertNil(t, got)
	})
}

func TestGetStringMapE(t *testing.T) {
	config := &Config{Object{"a": Object{"b": Int(1)}, "c": Int(2)}}

	t.Run("get object as map[string]Value", func(t *testing.T) {
		got, err := config.GetStringMapE("a")
		assertNoError(t, err)
		assertDeepEqual(t, got, map[string]Value{"b": Int(1)})
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetStringMapE("d")
		assertPathNotFoundError(t, err)
		assertNil(t, got)
	})

	t.Run("return an error if the value is not an object", func(t *testing.T) {
		got, err := config.GetStringMapE("c")
		assertError(t, err, errors.New("cannot parse value: 2 to Object!"))
		assertNil(t, got)
	})
}

func TestGetStringMapStringE(t *testing.T) {
	config := &Config{Object{"a": Object{"b": String("x y"), "e": Int(1)}, "c": Int(2)}}

	t.Run("get object as map[string]string with the raw string values", func(t *testing.T) {
		got, err := config.GetStringMapStringE("a")
		assertNoError(t, err)
		assertDeepEqual(t, got, map[string]string{"b": "x y", "e": "1"})
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetStringMapStringE("d")
		assertPathNotFoundError(t, err)
		assertNil(t, got)
	})

	t.Run("return an error if the value is not an object", func(t *testing.T) {
		got, err := config.GetStringMapStringE("c")
		assertError(t, err, errors.New("cannot parse value: 2 to Object!"))
		assertNil(t, got)
	})
}

func TestGetArrayE(t *testing.T) {
	config := &Config{Object{"a": Array{Int(1), Int(2)}, "b": Int(3)}}

	t.Run("get array", func(t *testing.T) {
		got, err := config.GetArrayE("a")
		assertNoError(t, err)
		assertDeepEqual(t, got, Array{Int(1), Int(2)})
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetArrayE("c")
		assertPathNotFoundError(t, err)
		assertNil(t, got)
	})

	t.Run("return an error if the value is not an array", func(t *testing.T) {
		got, err := config.GetArrayE("b")
		assertError(t, err, errors.New("cannot parse value: 3 to Array!"))
		assertNil(t, got)
	})
}

func TestGetIntSliceE(t *testing.T) {
	config := &Config{Object{"a": Array{Int(1), Int(2)}, "b": Array{String("c"), Int(1)}}}

	t.Run("get array as int slice", func(t *testing.T) {
		got, err := config.GetIntSliceE("a")
		assertNoError(t, err)
		assertDeepEqual(t, got, []int{1, 2})
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetIntSliceE("e")
		assertPathNotFoundError(t, err)
		assertNil(t, got)
	})

	t.Run("return an error if the array contains a non-int element", func(t *testing.T) {
		got, err := config.GetIntSliceE("b")
		assertError(t, err, errors.New("cannot parse value: c to int!"))
		assertNil(t, got)
	})

	t.Run("convert the whole numbers that are written as floats", func(t *testing.T) {
		config := &Config{Object{"a": Array{Float64(1), Int(2), Float32(300)}, "b": Array{Int(1), Float64(2.5)}}}

		got, err := config.GetIntSliceE("a")
		assertNoError(t, err)
		assertDeepEqual(t, got, []int{1, 2, 300})

		got, err = config.GetIntSliceE("b")
		assertError(t, err, errors.New("cannot parse value: 2.5 to int!"))
		assertNil(t, got)
	})

	t.Run("convert the whole numbers in strings, e.g. from the environment", func(t *testing.T) {
		t.Setenv("TEST_PORT", "8080")

		config, err := ParseString(`a = ["1", 2, "3.0", ${TEST_PORT}], b = [1, "2.5"]`)
		assertNoError(t, err)

		got, err := config.GetIntSliceE("a")
		assertNoError(t, err)
		assertDeepEqual(t, got, []int{1, 2, 3, 8080})

		got, err = config.GetIntSliceE("b")
		assertError(t, err, errors.New(`cannot parse value: "2.5" to int!`))
		assertNil(t, got)
	})
}

func TestGetStringSliceE(t *testing.T) {
	config := &Config{Object{"a": Array{String("x y"), Int(1)}, "b": Int(2)}}

	t.Run("get array as string slice with the raw string values", func(t *testing.T) {
		got, err := config.GetStringSliceE("a")
		assertNoError(t, err)
		assertDeepEqual(t, got, []string{"x y", "1"})
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetStringSliceE("c")
		assertPathNotFoundError(t, err)
		assertNil(t, got)
	})

	t.Run("return an error if the value is not an array", func(t *testing.T) {
		got, err := config.GetStringSliceE("b")
		assertError(t, err, errors.New("cannot parse value: 2 to Array!"))
		assertNil(t, got)
	})
}

func TestGetStringE(t *testing.T) {
	config := &Config{Object{"a": String("b"), "c": Int(2)}}

	t.Run("get string", func(t *testing.T) {
		got, err := config.GetStringE("a")
		assertNoError(t, err)
		assertEquals(t, got, "b")
	})

	t.Run("convert to string and return the value if it is not a string", func(t *testing.T) {
		got, err := config.GetStringE("c")
		assertNoError(t, err)
		assertEquals(t, got, "2")
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetStringE("d")
		assertPathNotFoundError(t, err)
		assertEquals(t, got, "")
	})
}

func TestGetIntE(t *testing.T) {
	config := &Config{Object{"a": Int(1), "b": String("2"), "c": String("xyz"), "d": Boolean(true)}}

	t.Run("get int", func(t *testing.T) {
		got, err := config.GetIntE("a")
		assertNoError(t, err)
		assertEquals(t, got, 1)
	})

	t.Run("convert the numeric string value to int", func(t *testing.T) {
		got, err := config.GetIntE("b")
		assertNoError(t, err)
		assertEquals(t, got, 2)
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetIntE("e")
		assertPathNotFoundError(t, err)
		assertEquals(t, got, 0)
	})

	t.Run("return an error if the value is a non-numeric string", func(t *testing.T) {
		got, err := config.GetIntE("c")
		assertError(t, err, errors.New(`strconv.Atoi: parsing "xyz": invalid syntax`))
		assertEquals(t, got, 0)
	})

	t.Run("return an error if the value cannot be converted to int", func(t *testing.T) {
		got, err := config.GetIntE("d")
		assertError(t, err, errors.New("cannot parse value: true to int!"))
		assertEquals(t, got, 0)
	})

	for input, want := range map[string]int{"10.0": 10, "-1e3": -1000, `"10.0"`: 10, `"2e9"`: 2000000000, "10.0${empty}": 10} {
		t.Run("convert a whole number that is written as a float: "+input, func(t *testing.T) {
			config, err := ParseString("empty = \"\"\na = " + input)
			assertNoError(t, err)

			got, err := config.GetIntE("a")
			assertNoError(t, err)
			assertEquals(t, got, want)
		})
	}

	t.Run("convert a large whole number", func(t *testing.T) {
		got, err := (&Config{Object{"a": Float64(math.MinInt / 2)}}).GetIntE("a")
		assertNoError(t, err)
		assertEquals(t, got, math.MinInt/2)
	})

	for _, value := range []Value{Float64(10.5), Float32(-0.5), Float64(-math.MinInt), Float64(-1e300)} {
		t.Run("return an error for a float that is not a whole number or does not fit: "+value.String(), func(t *testing.T) {
			got, err := (&Config{Object{"a": value}}).GetIntE("a")
			assertError(t, err, cannotParseError(value, "int"))
			assertEquals(t, got, 0)
		})
	}

	for _, text := range []string{"10.5", "1_000", "1e30", "inf"} {
		t.Run(fmt.Sprintf("return an error for the string %q", text), func(t *testing.T) {
			got, err := (&Config{Object{"a": String(text)}}).GetIntE("a")
			assertError(t, err, fmt.Errorf("strconv.Atoi: parsing %q: invalid syntax", text))
			assertEquals(t, got, 0)
		})
	}

	t.Run("return an error for a string with an integer that does not fit", func(t *testing.T) {
		got, err := (&Config{Object{"a": String("-9223372036854775809")}}).GetIntE("a")
		assertError(t, err, errors.New(`strconv.Atoi: parsing "-9223372036854775809": value out of range`))
		assertEquals(t, got, 0)
	})
}

func TestGetFloat32E(t *testing.T) {
	config := &Config{Object{"a": Float32(1.5), "b": Float64(2.5), "c": String("3.5"), "d": Boolean(true), "f": Int(-4)}}

	t.Run("get float32", func(t *testing.T) {
		got, err := config.GetFloat32E("a")
		assertNoError(t, err)
		assertEquals(t, got, float32(1.5))
	})

	t.Run("convert the int value to float32", func(t *testing.T) {
		got, err := config.GetFloat32E("f")
		assertNoError(t, err)
		assertEquals(t, got, float32(-4))
	})

	t.Run("convert the float64 value to float32", func(t *testing.T) {
		got, err := config.GetFloat32E("b")
		assertNoError(t, err)
		assertEquals(t, got, float32(2.5))
	})

	t.Run("convert the numeric string value to float32", func(t *testing.T) {
		got, err := config.GetFloat32E("c")
		assertNoError(t, err)
		assertEquals(t, got, float32(3.5))
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetFloat32E("e")
		assertPathNotFoundError(t, err)
		assertEquals(t, got, float32(0))
	})

	t.Run("return an error if the value cannot be converted to float32", func(t *testing.T) {
		got, err := config.GetFloat32E("d")
		assertError(t, err, errors.New("cannot parse value: true to float32!"))
		assertEquals(t, got, float32(0))
	})
}

func TestGetFloat64E(t *testing.T) {
	config := &Config{Object{"a": Float64(1.5), "b": Float32(2.5), "c": String("3.5"), "d": Boolean(true), "f": Int(-4)}}

	t.Run("get float64", func(t *testing.T) {
		got, err := config.GetFloat64E("a")
		assertNoError(t, err)
		assertEquals(t, got, 1.5)
	})

	t.Run("convert the int value to float64", func(t *testing.T) {
		got, err := config.GetFloat64E("f")
		assertNoError(t, err)
		assertEquals(t, got, -4.0)
	})

	t.Run("convert the float32 value to float64", func(t *testing.T) {
		got, err := config.GetFloat64E("b")
		assertNoError(t, err)
		assertEquals(t, got, 2.5)
	})

	t.Run("convert the numeric string value to float64", func(t *testing.T) {
		got, err := config.GetFloat64E("c")
		assertNoError(t, err)
		assertEquals(t, got, 3.5)
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetFloat64E("e")
		assertPathNotFoundError(t, err)
		assertEquals(t, got, 0.0)
	})

	t.Run("return an error if the value cannot be converted to float64", func(t *testing.T) {
		got, err := config.GetFloat64E("d")
		assertError(t, err, errors.New("cannot parse value: true to float64!"))
		assertEquals(t, got, 0.0)
	})
}

func TestGetBooleanE(t *testing.T) {
	config := &Config{Object{"a": Boolean(true), "b": String("yes"), "c": String("off"), "d": String("xyz"), "e": Int(1)}}

	t.Run("get boolean", func(t *testing.T) {
		got, err := config.GetBooleanE("a")
		assertNoError(t, err)
		assertEquals(t, got, true)
	})

	t.Run("convert the truthy string value to boolean", func(t *testing.T) {
		got, err := config.GetBooleanE("b")
		assertNoError(t, err)
		assertEquals(t, got, true)
	})

	t.Run("convert the falsy string value to boolean", func(t *testing.T) {
		got, err := config.GetBooleanE("c")
		assertNoError(t, err)
		assertEquals(t, got, false)
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetBooleanE("f")
		assertPathNotFoundError(t, err)
		assertEquals(t, got, false)
	})

	t.Run("return an error if the value is a non-boolean string", func(t *testing.T) {
		got, err := config.GetBooleanE("d")
		assertError(t, err, errors.New("cannot parse value: xyz to boolean!"))
		assertEquals(t, got, false)
	})

	t.Run("return an error if the value cannot be converted to boolean", func(t *testing.T) {
		got, err := config.GetBooleanE("e")
		assertError(t, err, errors.New("cannot parse value: 1 to boolean!"))
		assertEquals(t, got, false)
	})
}

func TestGetDurationE(t *testing.T) {
	config := &Config{Object{"a": Duration(5 * time.Second), "b": Boolean(true)}}

	t.Run("get duration", func(t *testing.T) {
		got, err := config.GetDurationE("a")
		assertNoError(t, err)
		assertEquals(t, got, 5*time.Second)
	})

	t.Run("return ErrPathNotFound for a non-existing path", func(t *testing.T) {
		got, err := config.GetDurationE("c")
		assertPathNotFoundError(t, err)
		assertEquals(t, got, time.Duration(0))
	})

	t.Run("return an error if the value is not a duration", func(t *testing.T) {
		got, err := config.GetDurationE("b")
		assertError(t, err, errors.New("cannot parse value: true to Duration!"))
		assertEquals(t, got, time.Duration(0))
	})

	for value, want := range map[Value]time.Duration{
		Int(5000):     5 * time.Second,
		Int(0):        0,
		Float64(-1.5): -1500 * time.Microsecond,
		Float32(0.1):  100 * time.Microsecond,
	} {
		t.Run(fmt.Sprintf("read the number %s as milliseconds", value), func(t *testing.T) {
			got, err := (&Config{Object{"a": value}}).GetDurationE("a")
			assertNoError(t, err)
			assertEquals(t, got, want)
		})
	}

	for text, want := range map[string]time.Duration{
		"9223372036854775807ns":  1<<63 - 1,
		"-9223372036854775808ns": -1 << 63,
		"30s":                    30 * time.Second,
		"10 seconds":             10 * time.Second,
		"1.5 hours":              90 * time.Minute,
		"1e3 s":                  1000 * time.Second,
		"-5 ms":                  -5 * time.Millisecond,
		" 2 \t days \n":          48 * time.Hour,
		"\uFEFF10\uFEFFs\uFEFF":  10 * time.Second,
		"30":                     30 * time.Millisecond,
		" 1.5 ":                  1500 * time.Microsecond,
	} {
		t.Run(fmt.Sprintf("convert the string %q", text), func(t *testing.T) {
			got, err := (&Config{Object{"a": String(text)}}).GetDurationE("a")
			assertNoError(t, err)
			assertEquals(t, got, want)
		})
	}

	for _, text := range []string{
		"", "s", "-", "30 foo", "ten seconds", "inf seconds", "nan s", "1 h 5 m", "1h5m", "1_000", "1_000s", "1_000.5s",
		"9223372037s", "-9223372037s", "9223372036854775808ns", "-9223372036854775809ns", "1e20 s", "-1e20 s", "9223372036855",
	} {
		t.Run(fmt.Sprintf("return an error for the string %q", text), func(t *testing.T) {
			got, err := (&Config{Object{"a": String(text)}}).GetDurationE("a")
			assertError(t, err, cannotParseError(String(text), "Duration"))
			assertEquals(t, got, time.Duration(0))
		})
	}

	t.Run("return an error for an unquoted duration that is too long", func(t *testing.T) {
		config, err := ParseString("a = 365000 days")
		assertNoError(t, err)

		got, err := config.GetDurationE("a")
		assertError(t, err, cannotParseError(String("365000 days"), "Duration"))
		assertEquals(t, got, time.Duration(0))
	})

	t.Run("convert quoted values and environment variables", func(t *testing.T) {
		t.Setenv("TEST_GET_DURATION", "30s")

		config, err := ParseString("a = \"10 seconds\"\nb = 5s\nb = ${?TEST_GET_DURATION}")
		assertNoError(t, err)
		assertEquals(t, config.GetDuration("a"), 10*time.Second)
		assertEquals(t, config.GetDuration("b"), 30*time.Second)
		assertEquals(t, config.GetString("b"), "30s")
	})
}

func TestWithFallback(t *testing.T) {
	config1 := &Config{Object{"a": String("aa"), "b": String("bb")}}
	config2 := &Config{Object{"a": String("aaa"), "c": String("cc")}}
	config3 := &Config{Array{Int(1), Int(2)}}
	config4 := &Config{Object{"a": String("aa")}}
	config5 := &Config{Object{"a": nil}}
	config6 := &Config{Object{"a": Object{"a": String("aa"), "b": String("bb")}}}

	t.Run("merge the given fallback config with the current config if the root of both of them are of type Object (for the same keys current config should override the fallback)", func(t *testing.T) {
		expected := &Config{Object{"a": String("aa"), "b": String("bb"), "c": String("cc")}}
		got := config1.WithFallback(config2)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return the current config if the root of the given fallback config is not an Object", func(t *testing.T) {
		got := config1.WithFallback(config3)
		assertDeepEqual(t, got, config1)
	})

	t.Run("return the current config if the root of it is not an Object", func(t *testing.T) {
		got := config3.WithFallback(config1)
		assertDeepEqual(t, got, config3)
	})

	t.Run("return the current value if new value is nil", func(t *testing.T) {
		got := config4.WithFallback(config5)
		assertDeepEqual(t, got, config4)
	})

	t.Run("rewrite the current value if old value is nil and new value is not nil", func(t *testing.T) {
		got := config5.WithFallback(config4)
		assertDeepEqual(t, got, config4)
	})

	t.Run("rewrite the current value if old value is nil and new value is not nil and Object", func(t *testing.T) {
		got := config5.WithFallback(config6)
		assertDeepEqual(t, got, config6)
	})

	t.Run("merge the current config only into the key it overrides if the fallback config has the value in more than one place", func(t *testing.T) {
		fallback, err := ParseString("a = { x = 1 }\nb = ${a}")
		assertNoError(t, err)
		current, err := ParseString("a = { y = 2 }")
		assertNoError(t, err)

		got := current.WithFallback(fallback)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"x": Int(1), "y": Int(2)}, "b": Object{"x": Int(1)}}})
		assertDeepEqual(t, fallback, &Config{Object{"a": Object{"x": Int(1)}, "b": Object{"x": Int(1)}}})
	})

	parse := func(t *testing.T, input string) *Config {
		t.Helper()
		config, err := ParseString(input)
		assertNoError(t, err)

		return config
	}

	for _, inputs := range [][]string{
		{"a { b = null, b { x = 1 } }", "a { b { z = 3 }, c = 4 }"},
		{"a { b = 5, b.x = 1 }", "a { b.z = 3, c = 4 }"},
		{"a { b { z = 3 }, b = [5], b { x = 1 } }", "a { b { z = 3 }, c = 4 }"},
		{"a { b = ${n}, b { x = 1 } }\nn = 5", "a { b { z = 3 }, c = 4 }"},
		{"a { b = null, b = ${o} }\no { x = 1 }", "a { b { z = 3 }, c = 4 }"},
		{"a { b = null, b { x = 1 }, b = ${o} }\no {}", "a { b { z = 3 }, c = 4 }"},
		{"a = { b = null } { b { x = 1 } }", "a { b { z = 3 }, c = 4 }"},
		{"a = { b = null } ${o}\no { b { x = 1 } }", "a { b { z = 3 }, c = 4 }"},
		{"a { b = null, b { x = 1 } }", "a = ${d}\nd { b { z = 3 }, c = 4 }"},
		{"a = ${?e}\na { b = null, b { x = 1 } }", "a { b { z = 3 }, c = 4 }"},
		{"a { b { x = 1 } }", "a { b = null }", "a { b { z = 3 }, c = 4 }"},
		{"a { b { x = 1 } }", "a { b = null, b { x = 2 } }", "a { b { z = 3 }, c = 4 }"},
		{"a { b = null, b { x = 1 } }", "a { b { z = 2 } }", "a { b { z = 3 }, c = 4 }"},
		{"a { c = 4 }", "a { b = null, b { x = 1 } }", "a { b { z = 3 } }"},
	} {
		t.Run(fmt.Sprintf("not merge an object into the one in the fallback config if the key has another value in between: %q", inputs), func(t *testing.T) {
			for _, resolved := range []bool{true, false} {
				parseString := ParseString
				if !resolved {
					parseString = ParseStringUnresolved
				}

				configs := make([]*Config, len(inputs))

				for i, input := range inputs {
					var err error
					configs[i], err = parseString(input)
					assertNoError(t, err)
				}

				last := len(configs) - 1
				toFirst, toLast := configs[0], configs[last]

				for i := 1; i <= last; i++ {
					toFirst, toLast = toFirst.WithFallback(configs[i]), configs[last-i].WithFallback(toLast)
				}

				for _, config := range []*Config{toFirst, toLast} {
					if !resolved {
						_, err := config.Resolve()
						assertNoError(t, err)
					}
					assertDeepEqual(t, config.GetObject("a"), Object{"b": Object{"x": Int(1)}, "c": Int(4)})
				}
			}
		})
	}

	t.Run("merge the object of a substitution that refers to an object with another value before it", func(t *testing.T) {
		got := parse(t, "o { p = null, p { x = 1 } }\na = ${o}\nb = ${o.p}\nl = [${o}]").WithFallback(parse(t, "a.p.z = 3\nb.z = 3\no.p.z = 3"))
		assertDeepEqual(t, got.GetRoot(), Object{
			"a": Object{"p": Object{"x": Int(1), "z": Int(3)}},
			"b": Object{"x": Int(1), "z": Int(3)},
			"l": Array{Object{"p": Object{"x": Int(1)}}},
			"o": Object{"p": Object{"x": Int(1)}},
		})
	})

	t.Run("merge the config at a path as the config it is from", func(t *testing.T) {
		config := parse(t, "a { b = null, b { x = 1 } }").WithFallback(parse(t, "a.y = 2"))
		got := config.GetConfig("a").WithFallback(parse(t, "b.z = 3"))
		assertDeepEqual(t, got.GetRoot(), Object{"b": Object{"x": Int(1)}, "y": Int(2)})
		got = config.GetConfig("a.b").WithFallback(parse(t, "z = 3"))
		assertDeepEqual(t, got.GetRoot(), Object{"x": Int(1), "z": Int(3)})
	})

	t.Run("merge a config that was resolved again as before", func(t *testing.T) {
		config, err := parse(t, "a = null, a { x = 1 }").Resolve()
		assertNoError(t, err)

		got := config.WithFallback(parse(t, "a.z = 3"))
		assertDeepEqual(t, got.GetRoot(), Object{"a": Object{"x": Int(1)}})
	})

	t.Run("merge the values that the root of the config has at the moment", func(t *testing.T) {
		config, fallback := parse(t, "a = null, a { x = 1 }, b = null, b { x = 1 }"), parse(t, "a.z = 3, b.z = 3")
		delete(config.GetRoot().(Object), "a")
		config.GetRoot().(Object)["b"] = Int(5)

		got := config.WithFallback(fallback)
		assertDeepEqual(t, got.GetRoot(), Object{"a": Object{"z": Int(3)}, "b": Int(5)})
	})
}

func TestResolve(t *testing.T) {
	t.Run("resolve the substitutions using the values of the fallback config", func(t *testing.T) {
		mainConfig, err := ParseStringUnresolved("namespace { key: ${namespace.other} }")
		assertNoError(t, err)
		fallbackConfig, err := ParseString("namespace { other: value }")
		assertNoError(t, err)
		got, err := mainConfig.WithFallback(fallbackConfig).Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"namespace": Object{"key": String("value"), "other": String("value")}}})
	})

	t.Run("keep the value of the fallback config if the current config overrides it with an unresolved optional substitution", func(t *testing.T) {
		mainConfig, err := ParseStringUnresolved("port = ${?nonExisting}")
		assertNoError(t, err)
		fallbackConfig, err := ParseString("port = 8080")
		assertNoError(t, err)
		got, err := mainConfig.WithFallback(fallbackConfig).Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"port": Int(8080)}})
	})

	t.Run("merge an object of the current config into a substitution of the fallback config that resolves to an object", func(t *testing.T) {
		mainConfig, err := ParseStringUnresolved("x { k = 1 }")
		assertNoError(t, err)
		fallbackConfig, err := ParseStringUnresolved("defaults { a = 1 }\nx = ${defaults}")
		assertNoError(t, err)
		got, err := mainConfig.WithFallback(fallbackConfig).Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"defaults": Object{"a": Int(1)}, "x": Object{"a": Int(1), "k": Int(1)}}})
	})

	t.Run("resolve the self-references of the current config to the values of the fallback config", func(t *testing.T) {
		mainConfig, err := ParseStringUnresolved("path = ${path}\":/x\"\na = ${?a} [2]\no = ${o} { y = 2 }")
		assertNoError(t, err)
		fallbackConfig, err := ParseStringUnresolved("path = \"/usr\"\na = [1]\no = { x = 1 }")
		assertNoError(t, err)
		got, err := mainConfig.WithFallback(fallbackConfig).Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"path": String("/usr:/x"),
			"a":    Array{Int(1), Int(2)},
			"o":    Object{"x": Int(1), "y": Int(2)},
		}})
	})

	t.Run("ignore an error in a value of the fallback config that the current config replaces", func(t *testing.T) {
		mainConfig, err := ParseStringUnresolved("a = ${b}\nb { c = 5, d = null }")
		assertNoError(t, err)
		fallbackConfig, err := ParseStringUnresolved("a { c += 1, d = ${nonExisting}, e = 4 }")
		assertNoError(t, err)
		got, err := mainConfig.WithFallback(fallbackConfig).Resolve()
		assertNoError(t, err)
		b := Object{"c": Int(5), "d": null}
		assertDeepEqual(t, got, &Config{Object{"a": Object{"c": Int(5), "d": null, "e": Int(4)}, "b": b}})
	})

	t.Run("return an error if a required substitution cannot be resolved", func(t *testing.T) {
		config, err := ParseStringUnresolved("a = ${nonExisting}")
		assertNoError(t, err)
		got, err := config.Resolve()
		assertError(t, err, errors.New("could not resolve substitution: ${nonExisting} to a value"))
		assertNil(t, got)
	})

	t.Run("leave the config unchanged if the resolution fails, so that it can be resolved again", func(t *testing.T) {
		config, err := ParseStringUnresolved("a = [${?TEST_RETRY_OPTIONAL}, ${TEST_RETRY_REQUIRED}]")
		assertNoError(t, err)

		got, err := config.Resolve()
		assertError(t, err, errors.New("could not resolve substitution: ${TEST_RETRY_REQUIRED} to a value"))
		assertNil(t, got)
		assertDeepEqual(t, config, &Config{Object{"a": Array{
			&Substitution{path: "TEST_RETRY_OPTIONAL", optional: true},
			&Substitution{path: "TEST_RETRY_REQUIRED", optional: false},
		}}})
		assertEquals(t, config.String(), "{a:[${?TEST_RETRY_OPTIONAL},${TEST_RETRY_REQUIRED}]}")

		t.Setenv("TEST_RETRY_OPTIONAL", "5")
		t.Setenv("TEST_RETRY_REQUIRED", "6")
		got, err = config.Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{String("5"), String("6")}}})
	})

	t.Run("omit a nil substitution of a config built in code like a nil value", func(t *testing.T) {
		var substitution *Substitution
		config := Object{"a": substitution, "b": Array{substitution, Int(1)}, "c": Object{"d": substitution}}.ToConfig()
		got, err := config.Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"b": Array{Int(1)}, "c": Object{}}})
	})

	t.Run("resolve the substitutions that refer to a nil substitution as undefined", func(t *testing.T) {
		var substitution *Substitution
		config, err := ParseStringUnresolved("b = ${?a}\nc = ${?a.x}")
		assertNoError(t, err)
		config.root.(Object)["a"] = substitution
		got, err := config.Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{}})

		config, err = ParseStringUnresolved("b = ${a}")
		assertNoError(t, err)
		config.root.(Object)["a"] = substitution
		got, err = config.Resolve()
		assertError(t, err, errors.New("could not resolve substitution: ${a} to a value"))
		assertNil(t, got)
	})

	t.Run("omit the fields with unresolved optional substitutions", func(t *testing.T) {
		config, err := ParseStringUnresolved("a = 1\nb = ${?nonExisting}")
		assertNoError(t, err)
		got, err := config.Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1)}})
	})

	t.Run("flatten the string value concatenations", func(t *testing.T) {
		config, err := ParseStringUnresolved("greeting = hello world")
		assertNoError(t, err)
		got, err := config.Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"greeting": String("hello world")}})
	})

	t.Run("keep an already resolved config unchanged", func(t *testing.T) {
		config, err := ParseString("a = 1\nb = ${a}")
		assertNoError(t, err)
		got, err := config.Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1), "b": Int(1)}})
	})

	t.Run("return the config as it is if the root is not an object", func(t *testing.T) {
		config, err := ParseString("[1, 2]")
		assertNoError(t, err)
		got, err := config.Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Array{Int(1), Int(2)}})
	})

	t.Run("not modify the original configs when the merged config is resolved", func(t *testing.T) {
		mainConfig, err := ParseStringUnresolved("arr = [${x}]")
		assertNoError(t, err)
		fallbackConfig, err := ParseString("x = 5")
		assertNoError(t, err)

		resolved, err := mainConfig.WithFallback(fallbackConfig).Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, resolved, &Config{Object{"x": Int(5), "arr": Array{Int(5)}}})
		assertDeepEqual(t, mainConfig, &Config{Object{"arr": Array{&Substitution{path: "x", optional: false}}}})

		otherFallback, err := ParseString("x = 7")
		assertNoError(t, err)
		resolvedAgain, err := mainConfig.WithFallback(otherFallback).Resolve()
		assertNoError(t, err)
		assertDeepEqual(t, resolvedAgain, &Config{Object{"x": Int(7), "arr": Array{Int(7)}}})
	})
}

func TestFind(t *testing.T) {
	t.Run("return nil if path does not contain any dot and there is no value with the given path", func(t *testing.T) {
		object := Object{"a": Int(1)}
		got := object.find("b")
		assertNil(t, got)
	})

	t.Run("find the value with the path that does not contain any dot", func(t *testing.T) {
		object := Object{"a": Int(1)}
		got := object.find("a")
		assertEquals(t, got, Int(1))
	})

	t.Run("return nil if path contains dot and there is no value with the sub-path", func(t *testing.T) {
		object := Object{"a": Object{"b": Int(1)}}
		got := object.find("c.b")
		assertNil(t, got)
	})

	t.Run("find the value with the path that contains dots", func(t *testing.T) {
		object := Object{"a": Object{"b": Int(1)}}
		got := object.find("a.b")
		assertEquals(t, got, Int(1))
	})

	t.Run("return nil if the path traverses through a non-object value", func(t *testing.T) {
		object := Object{"a": Int(1)}
		got := object.find("a.b")
		assertNil(t, got)
	})

	t.Run("find an object that follows another value of its key, and the values in it, in an unresolved config", func(t *testing.T) {
		config, err := ParseStringUnresolved("a = 1, a { b = 2 }")
		assertNoError(t, err)
		assertDeepEqual(t, config.Get("a"), Object{"b": Int(2)})
		assertDeepEqual(t, config.Get("a.b"), Int(2))
		assertEquals(t, config.String(), "{a:null, a:{b:2}}")
	})
}

func TestObject_String(t *testing.T) {
	t.Run("return the string of an empty object", func(t *testing.T) {
		got := Object{}.String()
		assertEquals(t, got, "{}")
	})

	t.Run("return the string of an object that contains a empty string", func(t *testing.T) {
		got := Object{"a": String("")}.String()
		assertEquals(t, got, "{a:\"\"}")
	})

	t.Run("return the string of an object that contains a single element", func(t *testing.T) {
		got := Object{"a": Int(1)}.String()
		assertEquals(t, got, "{a:1}")
	})

	t.Run("return the string of an object that contains multiple elements", func(t *testing.T) {
		got := Object{"a": Int(1), "b": Int(2)}.String()
		if got != "{a:1, b:2}" && got != "{b:2, a:1}" {
			fail(t, got, "{a:1, b:2}")
		}
	})

	t.Run("return the string of an object that contains a single element with the forbidden characters", func(t *testing.T) {
		got := Object{"a": String("!@#$%^&*()_+{}[];:',./<>?\"\\")}.String()
		assertEquals(t, got, "{a:\"!@#$%^&*()_+{}[];:',./<>?\\\"\\\\\"}")
	})

	t.Run("return the string of an object that contains multiple elements with the forbidden characters", func(t *testing.T) {
		got := Object{"a": String("!@#$%^&*()_+{}[];:',./<>?\"\\"), "b": Int(2)}.String()
		if got != "{a:\"!@#$%^&*()_+{}[];:',./<>?\\\"\\\\\", b:2}" && got != "{b:2, a:\"!@#$%^&*()_+{}[];:',./<>?\\\"\\\\\"}" {
			fail(t, got, "{a:\"!@#$%^&*()_+{}[];:',./<>?\\\"\\\\\", b:2}")
		}
	})

	t.Run("render a string value with quotes and backslashes so it parses back to the same value", func(t *testing.T) {
		for _, raw := range []string{`"quoted"`, `"`, `""`, `a"b`, `C:\path`, `back\slash`} {
			rendered := Object{"a": String(raw)}.String()

			reparsed, err := ParseString(rendered)
			if err != nil {
				fail(t, rendered, "a valid hocon string that parses without error")
				continue
			}

			if got := reparsed.GetString("a"); got != raw {
				fail(t, got, raw)
			}
		}
	})

	t.Run("render the string values and the keys so they parse back to the same strings and keys", func(t *testing.T) {
		for _, raw := range []string{"", " ", "a b", "a-b", "-a", "123", "1.5", "10s", "-1", "true", "null", "yes", "off",
			"include", "a//b", "x\ny", "x\ty", "\u2028", "é", "€", "a.b", "${x}", "#c", "+", "?", ".", ".a", "  lead"} {
			for _, object := range []Object{{"a": String(raw)}, {raw: Int(1)}} {
				rendered := object.String()

				reparsed, err := ParseString(rendered)
				if err != nil {
					fail(t, err, fmt.Sprintf("%q to parse", rendered))
					continue
				}

				assertDeepEqual(t, reparsed.GetRoot(), Value(object))
			}
		}
	})

	t.Run("render the durations so they parse back to the same durations", func(t *testing.T) {
		assertEquals(t, Object{"a": Duration(90 * time.Minute)}.String(), "{a:90m}")

		for _, duration := range []time.Duration{0, time.Minute, 90 * time.Minute, 1500 * time.Millisecond, 1500 * time.Nanosecond,
			24 * time.Hour, -time.Minute, 123456789 * time.Nanosecond} {
			rendered := Object{"a": Duration(duration)}.String()

			reparsed, err := ParseString(rendered)
			assertNoError(t, err)
			assertDeepEqual(t, reparsed.Get("a"), Value(Duration(duration)))
		}
	})

	t.Run("omit the undefined values of a config built in code", func(t *testing.T) {
		var substitution *Substitution
		assertEquals(t, Object{"a": nil, "b": Int(1)}.String(), "{b:1}")
		assertEquals(t, Object{"a": substitution}.String(), "{}")
		assertEquals(t, Array{nil, Int(1), substitution, Int(2)}.String(), "[1,2]")
		assertEquals(t, (&Config{}).String(), "{}")

		config, err := ParseStringUnresolved("a = ${?b}")
		assertNoError(t, err)
		assertEquals(t, config.WithFallback(&Config{Object{"a": substitution}}).String(), "{a:${?b}}")
	})

	for input, want := range map[string]string{
		"a = 1, a = ${?b}":                    "{a:1, a:${?b}}",
		"a = null, a = ${?b}":                 "{a:null, a:${?b}}",
		"a = 1, a = ${?b}, a = ${a} 2":        `{a:1, a:${?b}, a:${a}" 2"}`,
		"a = [1], a += 2":                     "{a:[1], a:${?a}[2]}",
		"a { x = 1 }, a = ${?b}, a { y = 2 }": "{a:{x:1}, a:${?b}, a:{y:2}}",
		"a = [{ x = 1, x = ${?b} }]":          "{a:[{x:1, x:${?b}}]}",
		// the null hides the x of the earlier object
		"a = ${?b}, a { x { y = 1 } }, a { x = 5, x { z = 2 } }": "{a:${?b}, a:{x:{y:1}}, a:{x:null, x:{z:2}}}",
	} {
		t.Run("write each definition of a key, so that the string is read as the same value: "+input, func(t *testing.T) {
			assertUnresolvedString(t, input, want)
		})
	}

	t.Run("quote only the strings and keys that are not letters, digits and '-' or that the parser reads as other values", func(t *testing.T) {
		assertEquals(t, Object{"a": String("a-b")}.String(), "{a:a-b}")
		assertEquals(t, Object{"a.b": Array{String("123"), String("true"), String("x y")}}.String(), `{"a.b":["123","true","x y"]}`)
	})
}

func TestArray_String(t *testing.T) {
	t.Run("return the string of an empty array", func(t *testing.T) {
		got := Array{}.String()
		assertEquals(t, got, "[]")
	})

	t.Run("return the string of an object that contains a empty string", func(t *testing.T) {
		got := Array{String("")}.String()
		assertEquals(t, got, "[\"\"]")
	})

	t.Run("return the string of an array that contains a single element", func(t *testing.T) {
		got := Array{Int(1)}.String()
		assertEquals(t, got, "[1]")
	})

	t.Run("return the string of an array that contains multiple elements", func(t *testing.T) {
		got := Array{Int(1), Int(2)}.String()
		assertEquals(t, got, "[1,2]")
	})

	t.Run("return the string of an array that contains a single elements with the ':' character", func(t *testing.T) {
		got := Array{String("!@#$%^&*()_+{}[];:',./<>?\"\\")}.String()
		assertEquals(t, got, "[\"!@#$%^&*()_+{}[];:',./<>?\\\"\\\\\"]")
	})

	t.Run("return the string of an array that contains multiple elements with the ':' character", func(t *testing.T) {
		got := Array{String("!@#$%^&*()_+"), String("{}[]|;':\",./<>?\\")}.String()
		assertEquals(t, got, "[\"!@#$%^&*()_+\",\"{}[]|;':\\\",./<>?\\\\\"]")
	})
}

func TestGet(t *testing.T) {
	t.Run("return nil if the root of config is not an Object", func(t *testing.T) {
		config := &Config{Array{Int(1)}}
		got := config.Get("a")
		assertNil(t, got)
	})

	t.Run("find the value if the root of config is an object and a value exist with the given path", func(t *testing.T) {
		config := &Config{Object{"a": Int(1)}}
		got := config.Get("a")
		assertEquals(t, got, Int(1))
	})

	t.Run("return nil if the root of config is an object but value with the given path does not exist", func(t *testing.T) {
		config := &Config{Object{"a": Int(1)}}
		got := config.Get("b")
		assertNil(t, got)
	})
}

func TestNewBooleanFromString(t *testing.T) {
	var testCases = []struct {
		input    string
		expected Boolean
	}{
		{"true", Boolean(true)},
		{"yes", Boolean(true)},
		{"on", Boolean(true)},
		{"false", Boolean(false)},
		{"no", Boolean(false)},
		{"off", Boolean(false)},
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("create the Boolean(%s) from the input string: %s", tc.expected, tc.input), func(t *testing.T) {
			got := newBooleanFromString(tc.input)
			assertEquals(t, got, tc.expected)
		})
	}

	t.Run("panic if the given string is not a boolean string", func(t *testing.T) {
		nonBooleanString := "nonBooleanString"
		assertPanic(t, func() { newBooleanFromString(nonBooleanString) }, fmt.Sprintf("cannot parse value: %s to Boolean!", nonBooleanString))
	})
}

func TestSubstitution_String(t *testing.T) {
	t.Run("return the string of required substitution", func(t *testing.T) {
		substitution := &Substitution{path: "a", optional: false}
		got := substitution.String()
		assertEquals(t, got, "${a}")
	})

	t.Run("return the string of optional substitution", func(t *testing.T) {
		substitution := &Substitution{path: "a", optional: true}
		got := substitution.String()
		assertEquals(t, got, "${?a}")
	})

	for input, want := range map[string]string{
		`"a:b" = [1], "a:b" += 2`: `{"a:b":[1], "a:b":${?"a:b"}[2]}`,
		`a { "b " += 1 }`:         `{a:{"b ":${?a."b "}[1]}}`,
		`a { "" += 1 }`:           `{a:{"":${?a.""}[1]}}`,
		`"a\u0007" += 1`:          `{"a\u0007":${?"a\u0007"}[1]}`,
		`a_b.c-1 += 1`:            `{"a_b":{c-1:${?a_b.c-1}[1]}}`,
	} {
		t.Run("quote only the keys with special characters: "+input, func(t *testing.T) {
			assertUnresolvedString(t, input, want)
		})
	}
}

func TestValueWithAlternative_String(t *testing.T) {
	t.Run("return the string of valueWithAlternative", func(t *testing.T) {
		substitution := Substitution{path: "a", optional: false}
		withAlt := valueWithAlternative{value: String("value"), alternative: &substitution}
		got := withAlt.String()
		assertEquals(t, got, "(value | ${a})")
	})
}

func TestConcatenation_String(t *testing.T) {
	for value, want := range map[string]string{
		`"" x`:               `" x"`,
		`"" ${?b}`:           `" "${?b}`,
		`x "" "y z"`:         `"x  y z"`,
		`[x y, "" z]`:        `["x y"," z"]`,
		`"tru"e`:             `"true"`,
		`60"s"`:              `"60s"`,
		`1.10 on null ${?b}`: `"1.10 on null "${?b}`,
		`${?b}1.10`:          `${?b}1.10`,

		"{ x = 1 } ${?b}":          "{x:1} ${?b}",
		"[1]  ${?b} [2]":           "[1]  ${?b} [2]",
		"${?b} \t${?c}":            "${?b} \t${?c}",
		"{ x = 1 }\u00A0${?b}":     "{x:1}\u00A0${?b}",
		"${?b}\"\"\"\n\"\"\"${?c}": `${?b}"\n"${?c}`,
		`${?b}""${?c}`:             `${?b}""${?c}`,
		`" "${?b}" "`:              `" "${?b}" "`,
	} {
		t.Run("return a string that is read as the same value: "+value, func(t *testing.T) {
			assertUnresolvedString(t, "a = "+value, "{a:"+want+"}")
		})
	}

	t.Run("join the values before and after undefined ones", func(t *testing.T) {
		var substitution *Substitution
		assertEquals(t, concatenation{String("x y"), nil, substitution, Float32(1.5)}.String(), `"x y1.5"`)
	})
}

func TestToConfig(t *testing.T) {
	object := Object{"a": Int(1)}
	got := object.ToConfig()
	assertDeepEqual(t, got.root, object)
}

func TestContainsObject(t *testing.T) {
	t.Run("return false if the concatenation does not contain an Object", func(t *testing.T) {
		concatenation := concatenation{String("a"), String("b")}
		got := concatenation.containsObject()
		assertEquals(t, got, false)
	})

	t.Run("return true if the concatenation contains an Object", func(t *testing.T) {
		concatenation := concatenation{Object{"a": String("aa")}, String("b")}
		got := concatenation.containsObject()
		assertEquals(t, got, true)
	})

	t.Run("return true if the concatenation contains a nil element and an Object", func(t *testing.T) {
		concatenation := concatenation{nil, Object{"a": String("aa")}}
		got := concatenation.containsObject()
		assertEquals(t, got, true)
	})

	t.Run("return false if the concatenation contains only nil and non-object elements", func(t *testing.T) {
		concatenation := concatenation{nil, String("b")}
		got := concatenation.containsObject()
		assertEquals(t, got, false)
	})
}
