package hocon

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestParseNegativeValues(t *testing.T) {
	minInt := -int(^uint(0)>>1) - 1
	for _, tc := range []struct {
		name  string
		input string
		want  Value
	}{
		{"integer", "-1", Int(-1)},
		{"minimum integer", strconv.Itoa(minInt), Int(minInt)},
		{"integer overflow text", strconv.Itoa(minInt) + "0", String(strconv.Itoa(minInt) + "0")},
		{"integer zero", "-0", Int(0)},
		{"decimal", "-1.5", Float64(-1.5)},
		{"fraction", "-0.25", Float64(-0.25)},
		{"exponent", "-1e2", Float64(-100)},
		{"positive exponent", "-1e+2", Float64(-100)},
		{"negative exponent", "-1e-2", Float64(-0.01)},
		{"uppercase exponent", "-1E+2", Float64(-100)},
		{"attached duration", "-2s", Duration(-2 * time.Second)},
		{"separated duration", "-2 seconds", Duration(-2 * time.Second)},
		{"decimal duration", "-1.5h", Duration(-90 * time.Minute)},
		{"separated decimal duration", "-1.5 hours", Duration(-90 * time.Minute)},
		{"quoted number", `"-1"`, String("-1")},
		{"text", "-foo", String("-foo")},
		{"multiple minuses", "--foo", String("--foo")},
		{"leading dot", "-.1", String("-.1")},
		{"version", "-1.2.3", String("-1.2.3")},
		{"number suffix", "-1foo", String("-1foo")},
		{"version suffix", "-1.2.3-SNAPSHOT", String("-1.2.3-SNAPSHOT")},
		{"hexadecimal text", "-0x10", String("-0x10")},
		{"binary text", "-0b10", String("-0b10")},
		{"octal text", "-0o10", String("-0o10")},
		{"hexadecimal float text", "-0x1.2p3", String("-0x1.2p3")},
		{"underscore text", "-1_000", String("-1_000")},
		{"decimal underscore text", "-1.2_3", String("-1.2_3")},
		{"duration underscore text", "-1_0s", String("-1_0s")},
		{"positive integer", "1", Int(1)},
		{"positive exponent control", "1e+2", Float64(100)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, context := range []struct {
				name  string
				input string
				want  *Config
			}{
				{"field", "value=" + tc.input, &Config{Object{"value": tc.want}}},
				{"array", "values=[" + tc.input + "]", &Config{Object{"values": Array{tc.want}}}},
				{"root array", "[" + tc.input + "]", &Config{Array{tc.want}}},
			} {
				t.Run(context.name, func(t *testing.T) {
					got, err := ParseString(context.input)
					assertNoError(t, err)
					assertDeepEqual(t, got, context.want)
				})
			}
		})
	}
}

func TestParseNumberLikeTexts(t *testing.T) {
	maxInt := strconv.Itoa(int(^uint(0) >> 1))
	for _, text := range []string{
		"0x10", "0XfF", "0xfg", "0x", "0b10", "0b12", "0o17", "0o9",
		"1_000", "1__0", "1_0s", "1.2_3", "0x1.2p3", "0x1p4", maxInt + "0",
	} {
		t.Run(text, func(t *testing.T) {
			for input, want := range map[string]*Config{
				"a=" + text + "\nb=1":  {Object{"a": String(text), "b": Int(1)}},
				"a=[" + text + ",1]":   {Object{"a": Array{String(text), Int(1)}}},
				"[" + text + "]":       {Array{String(text)}},
				"a=" + text + " foo":   {Object{"a": String(text + " foo")}},
				"a=foo " + text + "\n": {Object{"a": String("foo " + text)}},
			} {
				got, err := ParseString(input)
				assertNoError(t, err)
				assertDeepEqual(t, got, want)
			}
		})
	}
}

func TestParseNumberLikeTextsWithExponentPlus(t *testing.T) {
	for _, text := range []string{"1.5e+04_300K.dat", "1e+06_steps", "1E+1_0", "-1e+06_steps"} {
		t.Run(text, func(t *testing.T) {
			got, err := ParseString("a=" + text + "\nb=[1," + text + "]\nc=" + text + " foo")
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{Object{"a": String(text), "b": Array{Int(1), String(text)}, "c": String(text + " foo")}})
		})
	}

	for _, text := range []string{"1e+_5", "1_0e+5", "0x1p+4"} {
		t.Run("return an error for "+text, func(t *testing.T) {
			got, err := ParseString("a=" + text)
			assertError(t, err, invalidValueError(fmt.Sprintf("unknown value: %q", text), 1, 3))
			assertNil(t, got)
		})
	}
}

func TestParseNegativeIntegerSlice(t *testing.T) {
	config, err := ParseString("values=[-1,0,2,-3]")
	assertNoError(t, err)
	got, err := config.GetIntSliceE("values")
	assertNoError(t, err)
	assertDeepEqual(t, got, []int{-1, 0, 2, -3})
}

func TestParseNegativeUnquotedExponentPlus(t *testing.T) {
	for _, value := range []string{
		"-0x1.2p+3", "-0X1.2P+3", "-.1e+2", "--1e+2", "--.1e+2", "--0x1p+2",
		"-1-.2e+3", "-1foo.2e+3", "-1.2.3e+4", "-1e+2.3e+4", "-1e+2suffix.3e+4",
	} {
		for _, input := range []string{"value=" + value, "values=[" + value + "]", "[" + value + "]"} {
			t.Run(input, func(t *testing.T) {
				if _, err := ParseString(input); err == nil {
					t.Fatal("expected an error for plus in an unquoted string")
				}
			})
		}
	}
}

func TestParseMinusPrefixedPaths(t *testing.T) {
	config, err := ParseString("-key=-1\n-1=-2\nfoo-bar=-3\ncopy=${-key}\nnumeric=${-1}\ntext=${foo-bar}\nspaced=- 1")
	assertNoError(t, err)
	assertDeepEqual(t, config, &Config{Object{
		"-key": Int(-1), "-1": Int(-2), "foo-bar": Int(-3),
		"copy": Int(-1), "numeric": Int(-2), "text": Int(-3),
		"spaced": String("- 1"),
	}})
}

func TestParseMinusPrefixedDottedPaths(t *testing.T) {
	config, err := ParseString("-1.2=3\n-2.3.foo=4\ncopy=${-1.2}\nnested=${-2.3.foo}\noptional=${?-1.2}\nvalue=-1.5")
	assertNoError(t, err)
	assertDeepEqual(t, config, &Config{Object{
		"-1": Object{"2": Int(3)}, "-2": Object{"3": Object{"foo": Int(4)}},
		"copy": Int(3), "nested": Int(4), "optional": Int(3), "value": Float64(-1.5),
	}})
}

func TestParseMinusPrefixedPathPlus(t *testing.T) {
	for _, key := range []string{"-1e+2", "--1e+2", "-0x1p+2", "-1e+2.foo"} {
		for _, input := range []string{
			key + "=3",
			strconv.Quote(key) + "=3\ncopy=${" + key + "}",
			strconv.Quote(key) + "=3\ncopy=${?" + key + "}",
		} {
			t.Run(input, func(t *testing.T) {
				if _, err := ParseString(input); err == nil {
					t.Fatal("expected an error for plus in an unquoted path")
				}
			})
		}
	}
}

func TestParseHyphenatedNumericDottedPaths(t *testing.T) {
	config, err := ParseString("2024-01-15.total=5\n1-2.3=6\na.10-20.30=7\ncopy=${1-2.3}\nnested=${a.10-20.30}")
	assertNoError(t, err)
	assertDeepEqual(t, config, &Config{Object{
		"2024-01-15": Object{"total": Int(5)}, "1-2": Object{"3": Int(6)}, "a": Object{"10-20": Object{"30": Int(7)}},
		"copy": Int(6), "nested": Int(7),
	}})
}

func TestParseNumericDottedPaths(t *testing.T) {
	config, err := ParseString("a=1.5\n10.a=7\n10.b=[2.5]\n1.2.3x y=8\n1.5e3 { 2.5+=3.5 }\n4.\"5.6\"=9\ncopy=${10.a}\nnested=${1.2.3x y}")
	assertNoError(t, err)
	assertDeepEqual(t, config, &Config{Object{
		"a": Float64(1.5), "10": Object{"a": Int(7), "b": Array{Float64(2.5)}},
		"1": Object{"2": Object{"3x y": Int(8)}, "5e3": Object{"2": Object{"5": Array{Float64(3.5)}}}},
		"4": Object{"5.6": Int(9)}, "copy": Int(7), "nested": Int(8),
	}})
	assertEquals(t, config.GetInt("10.a"), 7)

	for input, want := range map[string]error{
		"10. = 1":        trailingPeriodError(1, 3),
		"10.":            trailingPeriodError(1, 3),
		"10.\na = 1":     trailingPeriodError(1, 3),
		"a.b.\nc = 1":    trailingPeriodError(1, 4),
		"a. // c\nb = 1": trailingPeriodError(1, 2),
		"10..a = 1":      adjacentPeriodsError(1, 4),
		"1.5":            invalidKeyValueSeparatorError("5", "", 1, 4),
	} {
		t.Run("return an error: "+input, func(t *testing.T) {
			got, err := ParseString(input)
			assertError(t, err, want)
			assertNil(t, got)
		})
	}
}

func TestParseString(t *testing.T) {
	t.Run("parse the string and return a pointer to the Config", func(t *testing.T) {
		got, err := ParseString("{a:1}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1)}})
	})

	t.Run("return the error if any error occurs in the parse() method", func(t *testing.T) {
		got, err := ParseString("{.a:1}")
		assertError(t, err, leadingPeriodError(1, 2))
		assertNil(t, got)
	})
}

func TestParseResource(t *testing.T) {
	t.Run("return an error if the resource cannot be read", func(t *testing.T) {
		for path, want := range map[string]string{
			"nonExistPath": "could not parse resource: open nonExistPath: no such file or directory",
			"testdata":     "could not parse resource: read testdata: is a directory",
		} {
			got, err := ParseResource(path)
			assertError(t, err, errors.New(want))
			assertNil(t, got)
		}
	})

	t.Run("parse and return a pointer to the config if there is no error", func(t *testing.T) {
		got, err := ParseResource("testdata/array.conf")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Array{Int(1), Int(2), Int(3)}})
	})
}

func TestParseStringUnresolved(t *testing.T) {
	t.Run("parse the string without resolving the substitutions", func(t *testing.T) {
		got, err := ParseStringUnresolved("a = 1\nb = ${a}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1), "b": &Substitution{path: "a", optional: false}}})
	})

	t.Run("parse the string containing unresolvable substitutions without an error", func(t *testing.T) {
		got, err := ParseStringUnresolved("namespace { key: ${namespace.other} }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"namespace": Object{"key": &Substitution{path: "namespace.other", optional: false}}}})
	})

	t.Run("return the parse errors", func(t *testing.T) {
		got, err := ParseStringUnresolved("{.a:1}")
		assertError(t, err, leadingPeriodError(1, 2))
		assertNil(t, got)
	})
}

func TestParseResourceUnresolved(t *testing.T) {
	t.Run("return an error if the resource cannot be read", func(t *testing.T) {
		got, err := ParseResourceUnresolved("nonExistPath")
		expectedError := fmt.Errorf("could not parse resource: open nonExistPath: no such file or directory")
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("parse the resource without resolving the substitutions", func(t *testing.T) {
		got, err := ParseResourceUnresolved("testdata/unresolved.conf")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"key": &Substitution{path: "fallback-value", optional: false}}})
	})
}

func TestParse(t *testing.T) {
	t.Run("try to parse as config array if the input starts with '[' and return the error from extractArray if any", func(t *testing.T) {
		parser := newParser(strings.NewReader("[5"))
		expectedError := invalidArrayError("parenthesis do not match", 1, 2)
		got, err := parser.parse()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("parse as config array if the input starts with '['", func(t *testing.T) {
		parser := newParser(strings.NewReader("[5]"))
		got, err := parser.parse()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Array{Int(5)}})
	})

	t.Run("return the same error if any error occurs in the extractObject method", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:5"))
		expectedError := invalidObjectError("parenthesis do not match", 1, 5)
		got, err := parser.parse()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return an invalidObjectError if the EOF is not reached after extractObject method returns", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:1}bb"))
		expectedError := invalidObjectError("invalid token bb", 1, 6)
		got, err := parser.parse()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return the same error if any error occurs in the resolveSubstitution method", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${b}"))
		expectedError := fmt.Errorf("could not resolve substitution: ${b} to a value")
		got, err := parser.parse()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("parse as object if the input does not start with '['", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:42}"))
		got, err := parser.parse()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(42)}})
	})

	// ###############################################################
	// ###############################################################
	t.Run("parse simple object", func(t *testing.T) {
		parser := newParser(strings.NewReader(`{a:"b"}`))
		got, err := parser.parse()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("b")}})
	})

	t.Run("parse simple array", func(t *testing.T) {
		parser := newParser(strings.NewReader(`["a", "b"]`))
		got, err := parser.parse()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Array{String("a"), String("b")}})
	})

	t.Run("parse nested object", func(t *testing.T) {
		parser := newParser(strings.NewReader(`{a: {c: "d"}}`))
		got, err := parser.parse()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"c": String("d")}}})
	})

	t.Run("parse with the omitted root braces", func(t *testing.T) {
		parser := newParser(strings.NewReader("a=1"))
		got, err := parser.parse()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1)}})
	})

	t.Run("parse the path key", func(t *testing.T) {
		parser := newParser(strings.NewReader(`{a.b:"c"}`))
		got, err := parser.parse()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"b": String("c")}}})
	})

	t.Run("parse the path key that contains a hyphen", func(t *testing.T) {
		parser := newParser(strings.NewReader(`a.b-1: "c"`))
		got, err := parser.parse()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"b-1": String("c")}}})
	})

	t.Run("parse the nested object with a key containing a hyphen", func(t *testing.T) {
		parser := newParser(strings.NewReader(`{a: {b-1: "c"}}`))
		got, err := parser.parse()
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"b-1": String("c")}}})
	})
}

func TestExtractObject(t *testing.T) {
	t.Run("extract empty object", func(t *testing.T) {
		parser := newParser(strings.NewReader("{}"))
		parser.advance() // move scanner to the first token for the test case
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{})
	})

	t.Run("extract object with the root braces omitted", func(t *testing.T) {
		parser := newParser(strings.NewReader("a=1"))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"a": Int(1)})
	})

	t.Run("extract simple object", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a=1}"))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"a": Int(1)})
	})

	t.Run("extract nested object", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a.b:1,c:2}"))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"a": Object{"b": Int(1)}, "c": Int(2)})
	})

	t.Run("extract nested object with the value of unquoted string", func(t *testing.T) {
		parser := newParser(strings.NewReader("x {a.b:10cc}"))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"x": Object{"a": Object{"b": String("10cc")}}})
	})

	t.Run("skip the comments inside objects", func(t *testing.T) {
		config := `{
			# this is a comment
			# this is also a comment
			a: 1
		}
		`
		parser := newParser(strings.NewReader(config))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"a": Int(1)})
	})

	t.Run("return the error if any error occurs in parseIncludedResource method", func(t *testing.T) {
		parser := newParser(strings.NewReader(`{include "testdata/array.conf"}`))
		parser.advance()
		expectedErr := errors.New("invalid value! at: testdata/array.conf:1:1, included file cannot contain an array as the root value")
		got, err := parser.extractObject()
		assertError(t, err, expectedErr)
		assertNil(t, got)
	})

	t.Run("merge the included object with the existing", func(t *testing.T) {
		parser := newParser(strings.NewReader(`b:2, include "testdata/a.conf"`))
		parser.advance()
		expected := Object{"a": Int(1), "b": Int(2)}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("merge multiple included objects with the existing", func(t *testing.T) {
		parser := newParser(strings.NewReader(
			`c:3
			include "testdata/a.conf"
			include "testdata/b.conf"
		`))
		parser.advance()
		expected := Object{"a": Int(1), "b": Int(2), "c": Int(3)}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("parse a comment between two includes", func(t *testing.T) {
		parser := newParser(strings.NewReader(
			`include "testdata/a.conf"
			# comment
			include "testdata/b.conf"
		`))
		parser.advance()
		expected := Object{"a": Int(1), "b": Int(2)}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	for input, want := range map[string]Object{
		`include "testdata/a.conf", c = 3`:                        {"a": Int(1), "c": Int(3)},
		`include "testdata/a.conf",c = 3`:                         {"a": Int(1), "c": Int(3)},
		`include file("testdata/a.conf"),`:                        {"a": Int(1)},
		"include \"testdata/a.conf\" # comment\n, c = 3":          {"a": Int(1), "c": Int(3)},
		`{include "testdata/a.conf", include "testdata/b.conf",}`: {"a": Int(1), "b": Int(2)},
		`o {include required(file("testdata/a.conf")), a.b = 2}`:  {"o": Object{"a": &valueWithAlternative{value: null, alternative: Object{"b": Int(2)}}}},
	} {
		t.Run("parse a comma after an include: "+input, func(t *testing.T) {
			parser := newParser(strings.NewReader(input))
			parser.advance()
			got, err := parser.extractObject()
			assertNoError(t, err)
			assertDeepEqual(t, got, want)
		})
	}

	t.Run("return an adjacentCommasError if there are two adjacent commas after an include", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include "testdata/a.conf",, c = 3`))
		parser.advance()
		got, err := parser.extractObject()
		assertError(t, err, adjacentCommasError(1, 27))
		assertNil(t, got)
	})

	t.Run("parse correctly if the last line is a comment", func(t *testing.T) {
		config := `{
			a: 1
			# this is a comment
		}
		`
		parser := newParser(strings.NewReader(config))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"a": Int(1)})
	})

	for forbiddenChar := range forbiddenCharacters {
		t.Run(fmt.Sprintf("return error if the key contains the forbidden character: %q", forbiddenChar), func(t *testing.T) {
			if forbiddenChar != "`" && forbiddenChar != `"` && forbiddenChar != "}" && forbiddenChar != "#" {
				parser := newParser(strings.NewReader(fmt.Sprintf("{%s:1}", forbiddenChar)))
				parser.advance()
				expectedError := invalidKeyError(forbiddenChar, 1, 2)
				got, err := parser.extractObject()
				assertError(t, err, expectedError)
				assertNil(t, got)
			}
		})
	}

	t.Run("return a leadingPeriodError if the key starts with a period '.'", func(t *testing.T) {
		parser := newParser(strings.NewReader("{.a:1}"))
		parser.advance()
		expectedError := leadingPeriodError(1, 2)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return a adjacentPeriodsError if the key contains two adjacent periods", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a..b:1}"))
		parser.advance()
		expectedError := adjacentPeriodsError(1, 4)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return a trailingPeriodError if the ends with a period", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a.:1}"))
		parser.advance()
		expectedError := trailingPeriodError(1, 3)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return the error if any error occurs while extracting the sub-object (with object start token after key)", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a{.b:1}}"))
		parser.advance()
		expectedError := leadingPeriodError(1, 4)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return the error if any error occurs while extracting the sub-object (with path expression as key)", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a.b.:1}"))
		parser.advance()
		expectedError := trailingPeriodError(1, 5)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return the error if any error occurs in extractValue method after equals separator", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a=&}"))
		parser.advance()
		expectedError := invalidValueError(fmt.Sprintf("unknown value: %q", "&"), 1, 4)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return merged object if the current value (after equals separator) is object and there is an existing object with the same key", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a={b:1},a={c:2}}"))
		parser.advance()
		expected := Object{"a": Object{"b": Int(1), "c": Int(2)}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("override the existing value if the current value (after equals separator) is object and there is an existing non-object with the same key", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a=1,a={c:2}}"))
		parser.advance()
		expected := Object{"a": &valueWithAlternative{value: null, alternative: Object{"c": Int(2)}}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("override the existing value if the current value (after equals separator) is not object", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a={b:1},a=2}"))
		parser.advance()
		expected := Object{"a": Int(2)}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return the error if any error occurs in extractValue method after colon separator", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:&}"))
		parser.advance()
		expectedError := invalidValueError(fmt.Sprintf("unknown value: %q", "&"), 1, 4)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return merged object if the current value (after colon separator) is object and there is an existing object with the same key", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:{b:1},a:{c:2}}"))
		parser.advance()
		expected := Object{"a": Object{"b": Int(1), "c": Int(2)}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return object containing a valueWithAlternative if the current value (after colon separator) is substitution and there is an existing substitution with the same key", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:1,b:2,c:${a},c:${b}}"))
		parser.advance()
		expected := Object{
			"a": Int(1),
			"b": Int(2),
			"c": &valueWithAlternative{value: &Substitution{path: "a", optional: false}, alternative: &Substitution{path: "b", optional: false}},
		}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return object containing a valueWithAlternative if the current value (after colon separator) is substitution and there is an existing object with the same key", func(t *testing.T) {
		parser := newParser(strings.NewReader("{b:2,c:{a:1},c:${b}}"))
		parser.advance()
		expected := Object{
			"b": Int(2),
			"c": &valueWithAlternative{value: Object{"a": Int(1)}, alternative: &Substitution{path: "b", optional: false}},
		}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return object containing a valueWithAlternative if the current value (after colon separator) is object and there is an existing substitution with the same key", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:1,c:${a},c:{b:2}}"))
		parser.advance()
		expected := Object{
			"a": Int(1),
			"c": &valueWithAlternative{value: &Substitution{path: "a", optional: false}, alternative: Object{"b": Int(2)}},
		}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return valueWithAlternative object if the current value (after colon separator) is substitution and the existing value is neither a substitution nor object", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:1,a:${?b}}"))
		parser.advance()
		expected := Object{
			"a": &valueWithAlternative{
				value:       Int(1),
				alternative: &Substitution{path: "b", optional: true},
			},
		}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("override the existing value if the current value (after colon separator) is object and there is an existing non-object with the same key", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:1,a:{c:2}}"))
		parser.advance()
		expected := Object{"a": &valueWithAlternative{value: null, alternative: Object{"c": Int(2)}}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("override the existing value if the current value (after colon separator) is not object", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:{b:1},a:2}"))
		parser.advance()
		expected := Object{"a": Int(2)}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return merged object if the current value (without separator) is object and there is an existing object with the same key", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a{b:1},a{c:2}}"))
		parser.advance()
		expected := Object{"a": Object{"b": Int(1), "c": Int(2)}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return overwritten object if a key is repeated three times, and the first occurrence is not an object", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a=1,a{b:1},a{c:2}}"))
		parser.advance()
		expected := Object{"a": &valueWithAlternative{value: null, alternative: Object{"b": Int(1), "c": Int(2)}}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return overwritten object if a key is repeated three times, and the second occurrence is not an object", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a{b:1},a=1,a{c:2}}"))
		parser.advance()
		expected := Object{"a": &valueWithAlternative{value: null, alternative: Object{"c": Int(2)}}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return overwritten object if a key is repeated three times, and the last occurrence is not an object", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a{b:1},a{c:2},a=1}"))
		parser.advance()
		expected := Object{"a": Int(1)}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("extract the quoted keys with any characters", func(t *testing.T) {
		parser := newParser(strings.NewReader(`{"+" = 1, "." = 2, ".a" = 3, b."?" = 4}`))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"+": Int(1), ".": Int(2), ".a": Int(3), "b": Object{"?": Int(4)}})
	})

	t.Run("extract object with the += separator as a self-reference followed by an array of the value", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a+=1, b { c += 2 }}"))
		parser.advance()
		expected := Object{
			"a": concatenation{&Substitution{path: "a", optional: true}, Array{Int(1)}},
			"b": Object{"c": concatenation{&Substitution{path: "b.c", optional: true}, Array{Int(2)}}},
		}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return error if '=' does not exist after '+'", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a+1}"))
		parser.advance()
		expectedError := invalidKeyValueSeparatorError("a", "+", 1, 3)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("extract only the sub-object and return if the isSubObject is given 'true'", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a.b:1,c:2}"))
		advanceScanner(t, parser, "b")
		got, err := parser.extractObject(true)
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"b": Int(1)})
	})

	t.Run("return the error if any error occurs while concatenating", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:b ${"))
		parser.advance()
		got, err := parser.extractObject()
		assertError(t, err, invalidSubstitutionError("missing closing parenthesis", 1, 7))
		assertNil(t, got)
	})

	t.Run("should break the concatenation loop if the checkAndConcatenate method returns false", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:[1] bb, c:d"))
		parser.advance()
		got, err := parser.extractObject()
		assertError(t, err, missingCommaError(1, 7))
		assertNil(t, got)
	})

	t.Run("concatenate multiple values if they are concatenable and in the same line", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:bb cc dd"))
		parser.advance()
		expected := Object{"a": concatenation{String("bb"), String(" "), String("cc"), String(" "), String("dd")}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertEquals(t, got.String(), expected.String())
	})

	t.Run("should parse properly if the line ends with a comment", func(t *testing.T) {
		parser := newParser(strings.NewReader(`name: value #this is a comment`))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"name": String("value")})
	})

	t.Run("should parse properly if the comment contains a `'` character (which results golang scanner to append `\n` to the latest token instead of a separate token)", func(t *testing.T) {
		config := `
		# it's a comment
		name: value
		`
		parser := newParser(strings.NewReader(config))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"name": String("value")})
	})

	t.Run("return missingCommaError if there is no comma or ASCII newline between the object elements", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:1 b:2}"))
		parser.advance()
		expectedError := missingCommaError(1, 7)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("skip comma between the object elements", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:1,b:2}"))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"a": Int(1), "b": Int(2)})
	})

	t.Run("return adjacentCommasError if there are two adjacent commas between the elements of the object", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:1,,b:2}"))
		parser.advance()
		expectedError := adjacentCommasError(1, 6)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return invalidObjectError if parenthesis do not match", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:1"))
		parser.advance()
		expectedError := invalidObjectError("parenthesis do not match", 1, 5)
		got, err := parser.extractObject()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("extract the object with unquoted string that starts with number and contains an 'e' (which causes Scanner library to recognize it as float)", func(t *testing.T) {
		parser := newParser(strings.NewReader("uuid: 123e4567-e89b-12d3-a456-426614174000"))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"uuid": String("123e4567-e89b-12d3-a456-426614174000")})
	})

	t.Run("extract the object that contains an array with substitution and concatenation", func(t *testing.T) {
		parser := newParser(strings.NewReader(`{x:a, y:b, arr: [${x}"."${y}]}`))
		parser.advance()
		got, err := parser.extractObject()
		expected := Object{
			"x": String("a"),
			"y": String("b"),
			"arr": Array{concatenation{
				&Substitution{path: "x", optional: false},
				String("."),
				&Substitution{path: "y", optional: false},
			}},
		}
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("should parse properly when the path expression key ends with a number", func(t *testing.T) {
		parser := newParser(strings.NewReader(`a.100:[1,2]`))
		parser.advance()
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"a": Object{"100": Array{Int(1), Int(2)}}})
	})
}

func TestMergeObjects(t *testing.T) {
	t.Run("merge objects", func(t *testing.T) {
		existing := Object{"b": Int(5)}
		new := Object{"c": Int(3)}
		expected := Object{"b": Int(5), "c": Int(3)}
		mergeObjects(existing, new)
		assertDeepEqual(t, existing, expected)
	})

	t.Run("merge objects recursively if both parameters contain the same key as of type Object", func(t *testing.T) {
		existing := Object{"b": Object{"e": Int(5)}}
		new := Object{"b": Object{"f": Int(7)}, "c": Int(3)}
		expected := Object{"b": Object{"e": Int(5), "f": Int(7)}, "c": Int(3)}
		mergeObjects(existing, new)
		assertDeepEqual(t, existing, expected)
	})

	t.Run("merge objects recursively, value from the second parameter should override the first one if any of them are not of type Object", func(t *testing.T) {
		existing := Object{"b": Object{"e": Int(5)}, "c": Int(3)}
		new := Object{"b": Int(7)}
		expected := Object{"b": Int(7), "c": Int(3)}
		mergeObjects(existing, new)
		assertDeepEqual(t, existing, expected)
	})

	t.Run("keep the existing value as the fallback if the new value is a substitution", func(t *testing.T) {
		substitution := &Substitution{path: "x", optional: true}
		existing := Object{"b": Int(5), "c": Object{"e": Int(5)}}
		new := Object{"b": substitution, "c": substitution}
		expected := Object{
			"b": &valueWithAlternative{value: Int(5), alternative: substitution},
			"c": &valueWithAlternative{value: Object{"e": Int(5)}, alternative: substitution},
		}
		mergeObjects(existing, new)
		assertDeepEqual(t, existing, expected)
	})

	t.Run("keep the existing unresolved value as the fallback if the new value is an object", func(t *testing.T) {
		substitution := &Substitution{path: "x", optional: false}
		existing := Object{"b": substitution, "c": Int(5)}
		new := Object{"b": Object{"e": Int(1)}, "c": Object{"e": Int(1)}}
		expected := Object{
			"b": &valueWithAlternative{value: substitution, alternative: Object{"e": Int(1)}},
			"c": &valueWithAlternative{value: null, alternative: Object{"e": Int(1)}},
		}
		mergeObjects(existing, new)
		assertDeepEqual(t, existing, expected)
	})

	t.Run("keep the existing value as the fallback of a new concatenation and below the definitions of a new value with alternative", func(t *testing.T) {
		substitution := &Substitution{path: "x", optional: true}
		existing := Object{"b": Object{"e": Int(5)}, "c": Object{"e": Int(5)}}
		new := Object{
			"b": concatenation{Object{"f": Int(1)}, String(" "), substitution},
			"c": &valueWithAlternative{value: Object{"f": Int(1)}, alternative: substitution},
		}
		expected := Object{
			"b": &valueWithAlternative{value: Object{"e": Int(5)}, alternative: concatenation{Object{"f": Int(1)}, String(" "), substitution}},
			"c": &valueWithAlternative{value: Object{"e": Int(5), "f": Int(1)}, alternative: substitution},
		}
		mergeObjects(existing, new)
		assertDeepEqual(t, existing, expected)
	})

	t.Run("merge into an object that overrides a non-object value, and not modify it in merges.object", func(t *testing.T) {
		overriding := func(object Object) Object {
			return Object{"b": &valueWithAlternative{value: null, alternative: object}}
		}
		existing := overriding(Object{"e": Int(5)})
		new := Object{"b": Object{"f": Int(1)}}

		got := newMerges().object(existing, new)
		assertDeepEqual(t, got, overriding(Object{"e": Int(5), "f": Int(1)}))
		assertDeepEqual(t, existing, overriding(Object{"e": Int(5)}))

		mergeObjects(existing, new)
		assertDeepEqual(t, existing, got)
	})
}

func TestResolveSubstitutions(t *testing.T) {
	t.Run("resolve valid substitution at the root level", func(t *testing.T) {
		object := Object{"a": Int(5), "b": &Substitution{path: "a", optional: false}}
		err := resolveSubstitutions(object)
		assertNoError(t, err)
	})

	t.Run("resolve to the environment variable if substitution path does not exist and an environment variable is set with the substitution path", func(t *testing.T) {
		testEnv := "TEST_ENV"
		substitution := &Substitution{path: testEnv, optional: false}
		object := Object{"a": Int(5), "b": substitution}
		err := os.Setenv(testEnv, "test")
		assertNoError(t, err)
		err = resolveSubstitutions(object)
		assertNoError(t, err)
		err = os.Unsetenv(testEnv)
		assertNoError(t, err)
	})

	t.Run("resolve to the environment variable if substitution path does not exist and environment variable is set and default value was provided", func(t *testing.T) {
		testEnv := "TEST_ENV"
		testEnvValue := "test"
		envSubstitution := &Substitution{path: testEnv, optional: false}
		staticWithEnv := &valueWithAlternative{value: String("static"), alternative: envSubstitution}
		object := Object{"a": staticWithEnv}
		err := os.Setenv(testEnv, testEnvValue)
		assertNoError(t, err)
		expected := String(testEnvValue)
		err = resolveSubstitutions(object)
		assertNoError(t, err)
		err = os.Unsetenv(testEnv)
		assertNoError(t, err)

		if expected != object["a"] {
			t.Errorf("expected value: %s from environment variable: %s, got: %s", expected, testEnv, object["a"])
		}
	})

	t.Run("resolve to the static value if substitution path does not exist and environment variable is not set and default value was not provided", func(t *testing.T) {
		defaultValue := String("default")
		envSubstitution := &Substitution{path: "TEST_ENV", optional: true}
		staticWithEnv := &valueWithAlternative{value: defaultValue, alternative: envSubstitution}
		object := Object{"a": staticWithEnv}
		err := resolveSubstitutions(object)
		assertNoError(t, err)

		if defaultValue != object["a"] {
			t.Errorf("expected default value: %s, got: %s", defaultValue, object["a"])
		}
	})

	t.Run("resolve transitive substitutions in unordered Object map", func(t *testing.T) {
		value := Int(5)
		object := Object{
			"a": value,
			"b": &Substitution{path: "a", optional: false},
			"c": &Substitution{path: "b", optional: false},
		}

		var err error

		r := newResolution()
		err = processSubstitution(object, object.find("c"), r, func(foundValue Value) { object["c"] = foundValue })
		assertNoError(t, err)
		err = processSubstitution(object, object.find("b"), r, func(foundValue Value) { object["b"] = foundValue })
		assertNoError(t, err)

		if value != object["b"] {
			t.Errorf("expected default value: %s, got: %s", value, object["b"])
		}

		if value != object["c"] {
			t.Errorf("expected default value: %s, got: %s", value, object["c"])
		}
	})

	t.Run("return an error if substitution cycle detected", func(t *testing.T) {
		object := Object{
			"a": &Substitution{path: "b", optional: false},
			"b": &Substitution{path: "c", optional: false},
			"c": &Substitution{path: "a", optional: false},
		}

		var err error

		err = processSubstitution(object, object.find("a"), newResolution(), func(foundValue Value) { object["c"] = foundValue })
		expectedErr := errors.New("detected substitution cycle: ${b}")
		assertError(t, err, expectedErr)
	})

	t.Run("return an error if cannot find required substitution and default value was provided", func(t *testing.T) {
		defaultValue := String("default")
		envSubstitution := &Substitution{path: "TEST_ENV", optional: false}
		staticWithEnv := &valueWithAlternative{value: defaultValue, alternative: envSubstitution}
		object := Object{"a": staticWithEnv}
		err := resolveSubstitutions(object)

		expectedErr := errors.New("could not resolve substitution: ${TEST_ENV} to a value")
		assertError(t, err, expectedErr)
	})

	t.Run("return an error for non-existing substitution path", func(t *testing.T) {
		substitution := &Substitution{path: "c", optional: false}
		object := Object{"a": Int(5), "b": substitution}
		err := resolveSubstitutions(object)
		expectedError := errors.New("could not resolve substitution: " + substitution.String() + " to a value")
		assertError(t, err, expectedError)
	})

	t.Run("remove the field if the optional substitution path does not exist", func(t *testing.T) {
		object := Object{"a": Int(5), "b": &Substitution{path: "c", optional: true}}
		err := resolveSubstitutions(object)
		assertNoError(t, err)
		assertDeepEqual(t, object, Object{"a": Int(5)})
	})

	t.Run("resolve valid substitution at the non-root level", func(t *testing.T) {
		subObject := Object{"c": &Substitution{path: "a", optional: false}}
		object := Object{"a": Int(5), "b": subObject}
		err := resolveSubstitutions(object, subObject)
		assertNoError(t, err)
	})

	t.Run("return invalid concatenation error if the concatenation contains an object and a different type", func(t *testing.T) {
		substitution := &Substitution{path: "a", optional: false}
		object := Object{"a": Int(5), "b": concatenation{Object{"aa": Int(1)}, substitution}}
		err := resolveSubstitutions(object)
		assertError(t, err, invalidConcatenationError())
	})

	t.Run("resolve the substitution in concatenation and merge the objects if the concatenation's every element is object", func(t *testing.T) {
		substitution := &Substitution{path: "a", optional: false}
		object := Object{"bb": Int(1)}
		root := Object{"a": Object{"aa": Int(5)}, "b": concatenation{object, substitution}}
		expected := Object{"aa": Int(5), "bb": Int(1)}
		err := resolveSubstitutions(root)
		got := root.find("b")
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("resolve valid substitution inside an array", func(t *testing.T) {
		subArray := Array{&Substitution{path: "a", optional: false}}
		object := Object{"a": Int(5), "b": subArray}
		err := resolveSubstitutions(object, subArray)
		assertNoError(t, err)
	})

	t.Run("return error for non-existing substitution path inside an array", func(t *testing.T) {
		substitution := &Substitution{path: "c", optional: false}
		subArray := Array{substitution}
		object := Object{"a": Int(5), "b": subArray}
		err := resolveSubstitutions(object, subArray)
		expectedError := errors.New("could not resolve substitution: " + substitution.String() + " to a value")
		assertError(t, err, expectedError)
	})

	t.Run("ignore the optional substitution inside an array if it's path does not exist", func(t *testing.T) {
		subArray := Array{&Substitution{path: "a", optional: true}}
		object := Object{"a": Int(5), "b": subArray}
		err := resolveSubstitutions(object, subArray)
		assertNoError(t, err)
	})

	t.Run("resolve valid substitution inside a concatenation", func(t *testing.T) {
		concatenation := concatenation{&Substitution{path: "a", optional: false}}
		object := Object{"a": Int(5), "b": concatenation}
		err := resolveSubstitutions(object, concatenation)
		assertNoError(t, err)
	})

	t.Run("return error for non-existing substitution path inside an concatenation", func(t *testing.T) {
		substitution := &Substitution{path: "c", optional: false}
		concatenation := concatenation{substitution}
		object := Object{"a": Int(5), "b": concatenation}
		err := resolveSubstitutions(object, concatenation)
		expectedError := errors.New("could not resolve substitution: " + substitution.String() + " to a value")
		assertError(t, err, expectedError)
	})

	t.Run("ignore the optional substitution inside an concatenation if it's path does not exist", func(t *testing.T) {
		concatenation := concatenation{&Substitution{path: "a", optional: true}}
		object := Object{"a": Int(5), "b": concatenation}
		err := resolveSubstitutions(object, concatenation)
		assertNoError(t, err)
	})

	t.Run("return error if subConfig is not an object, array or concatenation", func(t *testing.T) {
		subInt := Int(42)
		object := Object{"a": Int(5), "b": subInt}
		err := resolveSubstitutions(object, subInt)
		expectedError := invalidValueError("substitutions are only allowed in field values and array elements", 0, 0)
		assertError(t, err, expectedError)
	})

	t.Run("extract valueWithAlternative value with string type", func(t *testing.T) {
		parser := newParser(strings.NewReader("a: stringValue, a:${?b}"))
		parser.advance()
		expected := Object{"a": &valueWithAlternative{
			value:       String("stringValue"),
			alternative: &Substitution{path: "b", optional: true},
		}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("extract valueWithAlternative value with number type", func(t *testing.T) {
		parser := newParser(strings.NewReader("a: 1, a:${?b}"))
		parser.advance()
		expected := Object{"a": &valueWithAlternative{
			value:       Int(1),
			alternative: &Substitution{path: "b", optional: true},
		}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("extract valueWithAlternative value with duration type", func(t *testing.T) {
		parser := newParser(strings.NewReader("a: 1s, a:${?b}"))
		parser.advance()
		expected := Object{"a": &valueWithAlternative{
			value:       Duration(time.Second),
			alternative: &Substitution{path: "b", optional: true},
		}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("extract valueWithAlternative value with boolean type", func(t *testing.T) {
		parser := newParser(strings.NewReader("a: true, a:${?b}"))
		parser.advance()
		expected := Object{"a": &valueWithAlternative{
			value:       Boolean(true),
			alternative: &Substitution{path: "b", optional: true},
		}}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("extract valueWithAlternative value and overwrite alternatives", func(t *testing.T) {
		parser := newParser(strings.NewReader("a: static, a:${?b}"))
		parser.advance()
		expected := Object{
			"a": &valueWithAlternative{value: String("static"), alternative: &Substitution{path: "b", optional: true}},
		}
		got, err := parser.extractObject()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})
}

func TestNormalize(t *testing.T) {
	t.Run("remove the unresolved values from objects, arrays and concatenations", func(t *testing.T) {
		object := Object{
			"a": nil,
			"b": Array{Int(1), nil},
			"c": concatenation{String("x"), String(""), nil},
			"d": Object{"e": nil},
		}
		normalize(object)
		assertDeepEqual(t, object, Object{"b": Array{Int(1)}, "c": String("x"), "d": Object{}})
	})

	t.Run("keep the resolved simple values as they are", func(t *testing.T) {
		object := Object{"a": Int(1), "b": Array{String("x")}}
		normalize(object)
		assertDeepEqual(t, object, Object{"a": Int(1), "b": Array{String("x")}})
	})

	t.Run("remove the concatenation if all of its elements are removed", func(t *testing.T) {
		object := Object{"a": concatenation{nil, nil}}
		normalize(object)
		assertDeepEqual(t, object, Object{})
	})

	t.Run("flatten the string value concatenation into a single string", func(t *testing.T) {
		object := Object{"a": concatenation{String("x"), String(" "), String("y")}}
		normalize(object)
		assertDeepEqual(t, object, Object{"a": String("x y")})
	})

	t.Run("flatten the concatenation of strings and simple values into a single string", func(t *testing.T) {
		object := Object{"a": concatenation{String("port:"), String(" "), Int(8080), String(" "), Boolean(true)}}
		normalize(object)
		assertDeepEqual(t, object, Object{"a": String("port: 8080 true")})
	})

	t.Run("merge the concatenated objects into a single object", func(t *testing.T) {
		object := Object{"a": concatenation{Object{"x": Int(1)}, String(" "), Object{"y": Int(2)}}}
		_, err := normalize(object)
		assertNoError(t, err)
		assertDeepEqual(t, object, Object{"a": Object{"x": Int(1), "y": Int(2)}})
	})

	t.Run("append the concatenated arrays into a single array", func(t *testing.T) {
		object := Object{"a": concatenation{Array{Int(1)}, String(" "), Array{Int(2), Int(3)}}}
		_, err := normalize(object)
		assertNoError(t, err)
		assertDeepEqual(t, object, Object{"a": Array{Int(1), Int(2), Int(3)}})
	})

	t.Run("return an error if an object is concatenated with a non-object value", func(t *testing.T) {
		object := Object{"a": concatenation{Object{"x": Int(1)}, String("y")}}
		_, err := normalize(object)
		assertError(t, err, invalidConcatenationError())
	})

	t.Run("return an error if an array is concatenated with a non-array value", func(t *testing.T) {
		object := Object{"a": concatenation{Array{Int(1)}, String("y")}}
		_, err := normalize(object)
		assertError(t, err, invalidConcatenationError())
	})
}

func TestOmitUnresolvedOptionalSubstitutions(t *testing.T) {
	t.Run("omit the field if its value is an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("a = 1\nb = ${?c}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1)}})
		assertEquals(t, got.String(), "{a:1}")
	})

	t.Run("omit the array element if it is an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("a = [1, ${?c}, 2]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Int(1), Int(2)}}})
	})

	t.Run("drop the unresolved optional substitution from a concatenation", func(t *testing.T) {
		got, err := ParseString("a = abc${?c}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("abc")}})
	})

	t.Run("keep an empty string concatenated with an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("a = \"\"${?nonExisting}\nb = ${?nonExisting}\"\"\nc = ${a}\nd = [1, \"\"${?nonExisting}]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String(""), "b": String(""), "c": String(""), "d": Array{Int(1), String("")}}})
	})

	t.Run("keep a concatenation of empty strings", func(t *testing.T) {
		got, err := ParseString("a = \"\"\nb = ${a}${a}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String(""), "b": String("")}})
	})

	t.Run("override the previous value with an empty string concatenated with an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("a = 1\na = \"\"${?nonExisting}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("")}})
	})

	t.Run("keep the previous value if the field is overridden with an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("a = { y = 1 }\na = ${?nonExisting}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"y": Int(1)}}})
	})

	t.Run("keep the previous value if a path expression is overridden with an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("akka.loglevel = INFO\nakka.loglevel = ${?nonExisting}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"akka": Object{"loglevel": String("INFO")}}})
	})

	t.Run("keep the previous value of an object field if it is overridden with an unresolved optional substitution through a path expression", func(t *testing.T) {
		got, err := ParseString("db { host = localhost, port = 5432 }\ndb.host = ${?nonExisting}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"db": Object{"host": String("localhost"), "port": Int(5432)}}})
	})

	t.Run("override the previous value of a path expression with a resolved optional substitution", func(t *testing.T) {
		t.Setenv("TEST_ENV", "DEBUG")
		got, err := ParseString("akka.loglevel = INFO\nakka.loglevel = ${?TEST_ENV}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"akka": Object{"loglevel": String("DEBUG")}}})
	})

	t.Run("resolve to the object if an unresolved optional substitution is overridden with an object", func(t *testing.T) {
		got, err := ParseString("a = ${?nonExisting}\na = { y = 1 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"y": Int(1)}}})
	})

	t.Run("omit the field if it is overridden with another unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("a = ${?nonExisting1}\na = ${?nonExisting2}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{}})
	})

	t.Run("fall back through multiple unresolved optional substitutions to the original value", func(t *testing.T) {
		got, err := ParseString("a = 1\na = ${?nonExisting1}\na = ${?nonExisting2}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1)}})
	})

	t.Run("resolve the substitutions inside the fallback value if the alternative substitution is unresolved", func(t *testing.T) {
		got, err := ParseString("z = 5\na = [${z}]\na = ${?nonExisting}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"z": Int(5), "a": Array{Int(5)}}})
	})

	t.Run("return an error if a required substitution path refers to an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("b = ${?nonExisting}\na = ${b}")
		assertError(t, err, errors.New("could not resolve substitution: ${b} to a value"))
		assertNil(t, got)
	})

	t.Run("omit the field if its optional substitution path refers to another unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("b = ${?nonExisting}\na = ${?b}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{}})
	})

	t.Run("resolve a reference to an array that contains an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("b = [1, ${?nonExisting}]\nx = ${b}\ny = [${b}]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"b": Array{Int(1)}, "x": Array{Int(1)}, "y": Array{Array{Int(1)}}}})
	})

	t.Run("resolve a reference to an object that contains an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("b = { c = ${?nonExisting}, d = 1 }\nx = ${b}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"b": Object{"d": Int(1)}, "x": Object{"d": Int(1)}}})
	})

	t.Run("resolve a reference to a concatenation that contains an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("b = [1] ${?nonExisting}\nx = ${b}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"b": Array{Int(1)}, "x": Array{Int(1)}}})
	})

	t.Run("return an error if a required substitution path refers to a concatenation of unresolved optional substitutions", func(t *testing.T) {
		got, err := ParseString("b = ${?nonExisting1}${?nonExisting2}\na = ${b}")
		assertError(t, err, errors.New("could not resolve substitution: ${b} to a value"))
		assertNil(t, got)
	})

	t.Run("return an error if a required substitution path refers to a field overridden with another unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("b = ${?nonExisting1}\nb = ${?nonExisting2}\na = ${b}")
		assertError(t, err, errors.New("could not resolve substitution: ${b} to a value"))
		assertNil(t, got)
	})

	t.Run("keep the previous value if the optional substitution path refers to a concatenation of unresolved optional substitutions", func(t *testing.T) {
		got, err := ParseString("a = 1\na = ${?b}\nb = ${?nonExisting1}${?nonExisting2}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1)}})
	})

	t.Run("resolve to the environment variable if the substitution path refers to a concatenation of unresolved optional substitutions", func(t *testing.T) {
		t.Setenv("TEST_ENV", "test")
		got, err := ParseString("TEST_ENV = ${?nonExisting1}${?nonExisting2}\na = ${TEST_ENV}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("test")}})
	})

	t.Run("return an error if a required substitution path traverses through a non-object value", func(t *testing.T) {
		got, err := ParseString("x = 1\na = ${x.y}")
		assertError(t, err, errors.New("could not resolve substitution: ${x.y} to a value"))
		assertNil(t, got)
	})

	t.Run("merge the concatenated objects into the enclosing object instead of the root object", func(t *testing.T) {
		got, err := ParseString("x = { z = 1 }\nouter {\n  a = ${x}\n  a = { y = 2 }\n}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"x":     Object{"z": Int(1)},
			"outer": Object{"a": Object{"z": Int(1), "y": Int(2)}},
		}})
	})

	// the inputs are parsed repeatedly, as the result must not depend on the random order of the map iteration
	for _, tc := range []struct {
		name     string
		input    string
		expected Object
	}{
		{"omit an optional substitution that refers to the object it is in", "a = { b = ${?a} }", Object{"a": Object{}}},
		{"omit the optional substitutions that refer to each other", "x = ${?c}\nc = ${?x}", Object{}},
		{"omit the optional substitutions of a longer cycle", "x = ${?y}\ny = ${?z}\nz = ${?x}", Object{}},
		{"omit the optional substitutions of a cycle inside an object", "a = { b = ${?a.c}, c = ${?a.b} }", Object{"a": Object{}}},
		{"omit an optional substitution that is part of a cycle through an object", "x = ${?c}\nc = { d = ${?x} }",
			Object{"x": Object{}, "c": Object{}}},
		{"omit an optional substitution that is part of a cycle from an array", "a = [1, ${?a}]", Object{"a": Array{Int(1)}}},
		{"keep the rest of a concatenation that is part of a cycle", "x = ${?y}${?z}\ny = ${?x}\nz = 1",
			Object{"x": Int(1), "y": Int(1), "z": Int(1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i := 0; i < 50; i++ {
				got, err := ParseString(tc.input)
				assertNoError(t, err)
				assertDeepEqual(t, got, &Config{tc.expected})
			}
		})
	}

	t.Run("not resolve an optional substitution that is part of a cycle to the environment variable", func(t *testing.T) {
		t.Setenv("TEST_ENV", "test")
		got, err := ParseString("TEST_ENV = { b = ${?TEST_ENV} }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"TEST_ENV": Object{}}})
	})

	t.Run("return an error if a required substitution is part of a cycle with an optional one", func(t *testing.T) {
		for _, input := range []string{"x = ${c}\nc = ${?x}", "x = ${?c}\nc = ${x}"} {
			for i := 0; i < 50; i++ {
				got, err := ParseString(input)
				if err == nil {
					t.Fatalf("expected an error for %q but did not get one", input)
				}
				assertNil(t, got)
			}
		}
	})
}

func TestSelfReferentialSubstitutions(t *testing.T) {
	t.Run("keep the previous value of a field for an optional self-reference", func(t *testing.T) {
		got, err := ParseString("c = 5\nc = ${?c}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"c": Int(5)}})
	})

	t.Run("keep the previous value of a field for a required self-reference", func(t *testing.T) {
		got, err := ParseString("c = 5\nc = ${c}\nc = ${c}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"c": Int(5)}})
	})

	t.Run("concatenate the previous value of a field with the new one", func(t *testing.T) {
		got, err := ParseString("p = [a]\np = ${p} [b]\ns = x\ns = ${?s}y\no = {a = 1}\no = ${o} {b = 2}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"p": Array{String("a"), String("b")},
			"s": String("xy"),
			"o": Object{"a": Int(1), "b": Int(2)},
		}})
	})

	t.Run("concatenate the previous value of a field after the new one", func(t *testing.T) {
		got, err := ParseString("s = x\ns = y ${s}\np = [a]\np = [b] ${?p}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"s": String("y x"), "p": Array{String("b"), String("a")}}})
	})

	t.Run("not look back for a field that substitutions cannot refer to", func(t *testing.T) {
		got, err := ParseString("\"a.b\" = x y\nl = [{c = x y}]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a.b": String("x y"), "l": Array{Object{"c": String("x y")}}}})
	})

	t.Run("look back to the previous value of a field set in another object block", func(t *testing.T) {
		got, err := ParseString("a.b = 1\na { b = ${a.b} }\nfoo { c = 2, c = ${?foo.c} }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"b": Int(1)}, "foo": Object{"c": Int(2)}}})
	})

	t.Run("resolve other references to a self-referential field", func(t *testing.T) {
		got, err := ParseString("c = 5\nd = ${c}\nc = ${c}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"c": Int(5), "d": Int(5)}})
	})

	t.Run("omit an optional self-reference without a previous value", func(t *testing.T) {
		got, err := ParseString("c : ${?c}\np = ${?p} [b]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"p": Array{String("b")}}})
	})

	t.Run("not resolve an optional self-reference without a previous value to the environment variable", func(t *testing.T) {
		t.Setenv("TEST_SELF_REFERENCE", "env")
		got, err := ParseString("TEST_SELF_REFERENCE = ${?TEST_SELF_REFERENCE}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{}})

		got, err = ParseString("TEST_SELF_REFERENCE = ${?TEST_SELF_REFERENCE}x")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"TEST_SELF_REFERENCE": String("x")}})
	})

	t.Run("return an error for a required self-reference without a previous value even if the environment variable is set", func(t *testing.T) {
		t.Setenv("TEST_SELF_REFERENCE", "env")
		got, err := ParseString("TEST_SELF_REFERENCE = ${TEST_SELF_REFERENCE}")
		assertError(t, err, errors.New("detected substitution cycle: ${TEST_SELF_REFERENCE}"))
		assertNil(t, got)
	})

	t.Run("return an error for a required self-reference without a previous value", func(t *testing.T) {
		got, err := ParseString("c = ${c}")
		assertError(t, err, errors.New("detected substitution cycle: ${c}"))
		assertNil(t, got)
	})

	t.Run("resolve a self-reference in an included file to the value of the including file", func(t *testing.T) {
		got, err := ParseResource("testdata/self-reference.conf")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("1 2")}})
	})

	// the inputs are parsed repeatedly, as the result must not depend on the random order of the map iteration
	parseRepeatedly := func(t *testing.T, input string, expected *Config) {
		t.Helper()
		for i := 0; i < 50; i++ {
			got, err := ParseString(input)
			assertNoError(t, err)
			assertDeepEqual(t, got.GetRoot(), expected.GetRoot())
		}
	}

	t.Run("append to the previous array value of the key", func(t *testing.T) {
		parseRepeatedly(t, "a = [1]\na = ${a} [2]", &Config{Object{"a": Array{Int(1), Int(2)}}})
	})

	t.Run("append to the previous string value of the key", func(t *testing.T) {
		parseRepeatedly(t, "path = \"a:b:c\"\npath = ${path}\":d\"", &Config{Object{"path": String("a:b:c:d")}})
	})

	t.Run("resolve a self-reference to the previous object value of the key", func(t *testing.T) {
		parseRepeatedly(t, "foo = { a = 1 }\nfoo = ${foo}", &Config{Object{"foo": Object{"a": Int(1)}}})
	})

	t.Run("merge an object into the previous object value of the key", func(t *testing.T) {
		parseRepeatedly(t, "b = { c = 1 }\nb = ${b} { d = 2 }", &Config{Object{"b": Object{"c": Int(1), "d": Int(2)}}})
	})

	t.Run("keep the previous value of the key for an optional self-reference", func(t *testing.T) {
		parseRepeatedly(t, "a = 1\na = ${?a}", &Config{Object{"a": Int(1)}})
	})

	t.Run("resolve a chain of self-references", func(t *testing.T) {
		parseRepeatedly(t, "a = 1\na = ${a} 2\na = ${a} 3", &Config{Object{"a": String("1 2 3")}})
	})

	t.Run("resolve a self-reference of a path expression", func(t *testing.T) {
		parseRepeatedly(t, "x.a = 1\nx.a = ${x.a} 2", &Config{Object{"x": Object{"a": String("1 2")}}})
	})

	t.Run("resolve a self-reference to a child of the previous value of the key", func(t *testing.T) {
		parseRepeatedly(t, "foo = { a = { c = 1 } }\nfoo = ${foo.a}\nfoo = { a = 2 }", &Config{Object{"foo": Object{"a": Int(2), "c": Int(1)}}})
	})

	t.Run("resolve a self-referential key that is also referenced from another field", func(t *testing.T) {
		parseRepeatedly(t, "x = ${a}\na = [1]\na = ${a} [2]", &Config{Object{"x": Array{Int(1), Int(2)}, "a": Array{Int(1), Int(2)}}})
	})

	t.Run("resolve a self-reference to a child that is also referenced from another field", func(t *testing.T) {
		parseRepeatedly(t, "x = ${foo.a}\nfoo = { a = { c = 1 } }\nfoo = ${foo.a}", &Config{Object{
			"x":   Object{"c": Int(1)},
			"foo": Object{"a": Object{"c": Int(1)}, "c": Int(1)},
		}})
	})

	t.Run("resolve a self-reference through another field", func(t *testing.T) {
		parseRepeatedly(t, "a = 1\na = ${b}\nb = ${a}", &Config{Object{"a": Int(1), "b": Int(1)}})
	})

	t.Run("return an error for a reference to the key inside an object of its new value", func(t *testing.T) {
		for i := 0; i < 50; i++ {
			got, err := ParseString("a = 1\na = { b = ${a} }")
			assertError(t, err, errors.New("detected substitution cycle: ${a}"))
			assertNil(t, got)
		}
	})

	t.Run("return an error if the previous value of a self-referential key refers to the key", func(t *testing.T) {
		for i := 0; i < 50; i++ {
			got, err := ParseString("a = { b = ${a} }\na = ${a}")
			assertError(t, err, errors.New("detected substitution cycle: ${a}"))
			assertNil(t, got)
		}
	})

	t.Run("return an error for a required self-reference if the previous value is undefined", func(t *testing.T) {
		got, err := ParseString("a = ${?nonExisting}\na = ${a} 2")
		assertError(t, err, errors.New("could not resolve substitution: ${a} to a value"))
		assertNil(t, got)
	})

	t.Run("resolve a self-reference inside an object to the value in an earlier object of the same concatenation", func(t *testing.T) {
		parseRepeatedly(t, "a = { b = 1 } { c = 2 } { b = ${a.b} 3 }", &Config{Object{"a": Object{"b": String("1 3"), "c": Int(2)}}})
		parseRepeatedly(t, "a = { b = 1 }\na = { b = 2 } { b = 3 } { b = ${a.b} }", &Config{Object{"a": Object{"b": Int(3)}}})
	})

	t.Run("resolve the self-reference of the first definition of a key to undefined when a later definition refers to it", func(t *testing.T) {
		parseRepeatedly(t, "a = ${?a} [1]\na = ${?a} [2]\na = ${?a} [3]\ns = ${?s}x\ns = ${?s}y\nx { b = ${?x.b} [1] }\nx { b = ${?x.b} [2] }",
			&Config{Object{"a": Array{Int(1), Int(2), Int(3)}, "s": String("xy"), "x": Object{"b": Array{Int(1), Int(2)}}}})
	})

	t.Run("return an error for a required self-reference of the first definition of a key", func(t *testing.T) {
		got, err := ParseString("a = ${a} [1]\na = ${?a} [2]")
		assertError(t, err, errors.New("detected substitution cycle: ${a}"))
		assertNil(t, got)
	})

	t.Run("look back to the previous value of a field of an object that is defined again with a substitution", func(t *testing.T) {
		parseRepeatedly(t, "v = { a += 1 }\nv = ${?nonExisting} { a += 2 }", &Config{Object{"v": Object{"a": Array{Int(1), Int(2)}}}})
		parseRepeatedly(t, "v = { a = x }\nv = ${?nonExisting} { a = ${v.a}y }\nv = ${?nonExisting} { a = ${v.a}z }",
			&Config{Object{"v": Object{"a": String("xyz")}}})
		parseRepeatedly(t, "s = { t { l += 1 } }\ns = ${?nonExisting} { t { l += 2 } }",
			&Config{Object{"s": Object{"t": Object{"l": Array{Int(1), Int(2)}}}}})
		parseRepeatedly(t, "x = { b = 0 }\nv = { a = [1] }\nv = ${x} { a = ${v.a} [2] }\nv = ${x} { a = ${v.a} [3] }", &Config{Object{
			"x": Object{"b": Int(0)},
			"v": Object{"a": Array{Int(1), Int(2), Int(3)}, "b": Int(0)},
		}})
	})

	t.Run("resolve the other references to a field that looks back in an object that is defined again with a substitution", func(t *testing.T) {
		values := Array{Int(1), Int(2), Int(3)}
		parseRepeatedly(t, "a = ${v.l}\nv = { l = [1], m = ${v.l} }\nv = ${?nonExisting} { l += 2 }\nv = ${?nonExisting} { l += 3 }\nw = ${v.l}",
			&Config{Object{"a": values, "v": Object{"l": values, "m": values}, "w": values}})
	})

	t.Run("resolve the other references to a field whose first definition refers to itself", func(t *testing.T) {
		path := Array{String("/bin")}
		parseRepeatedly(t, "a = ${path}\nb = ${?path}\npath += \"/bin\"\nz = ${path}", &Config{Object{"a": path, "b": path, "path": path, "z": path}})
	})

	t.Run("not look back from a field to the value that a later object has for it", func(t *testing.T) {
		parseRepeatedly(t, "v = { a = ${v.a} [1], a = ${?v.a} [2] }\nv = ${?nonExisting} { a = [3], a = [4] }",
			&Config{Object{"v": Object{"a": Array{Int(4)}}}})
		parseRepeatedly(t, "v = ${?nonExisting} { a += 1 }\nv.a += 2", &Config{Object{"v": Object{"a": Array{Int(2)}}}})
	})

	t.Run("resolve a self-reference to the object that contains the key to the object with the previous value of the key", func(t *testing.T) {
		parseRepeatedly(t, "a = { k = 1, k = ${?a}, m = 2 }\nb = ${a}", &Config{Object{
			"a": Object{"k": Object{"k": Int(1), "m": Int(2)}, "m": Int(2)},
			"b": Object{"k": Object{"k": Int(1), "m": Int(2)}, "m": Int(2)},
		}})
		// the fields that are resolved before the object reach it through its key
		parseRepeatedly(t, "a = ${?v.k}\nv = { k = 1, k = ${?v}, m = 2 }", &Config{Object{
			"a": Object{"k": Int(1), "m": Int(2)},
			"v": Object{"k": Object{"k": Int(1), "m": Int(2)}, "m": Int(2)},
		}})
		parseRepeatedly(t, "a = ${?v.o.k}\nv = { o = { k = 1, k = ${?v} }, m = 2 }", &Config{Object{
			"a": Object{"o": Object{"k": Int(1)}, "m": Int(2)},
			"v": Object{"o": Object{"k": Object{"o": Object{"k": Int(1)}, "m": Int(2)}}, "m": Int(2)},
		}})
		parseRepeatedly(t, "a = ${?v.o.k}\nv = { o = { k = 1, k = ${?v} }, o = ${?nonExisting} }", &Config{Object{
			"a": Object{"o": Object{"k": Int(1)}},
			"v": Object{"o": Object{"k": Object{"o": Object{"k": Int(1)}}}},
		}})
		parseRepeatedly(t, "a = ${?v.k}\nv = ${?nonExisting} { k = 1, k = ${?v} }", &Config{Object{
			"a": Object{"k": Int(1)},
			"v": Object{"k": Object{"k": Int(1)}},
		}})
		parseRepeatedly(t, "l = [{ k = 1, k = ${?l} }]", &Config{Object{"l": Array{Object{"k": Array{Object{"k": Int(1)}}}}}})
	})

	t.Run("resolve a self-reference through a concatenation of another field", func(t *testing.T) {
		parseRepeatedly(t, "a = 1\na = ${b} 2\nb = ${a} 3", &Config{Object{"a": String("1 3 2"), "b": String("1 3")}})
	})

	t.Run("resolve optional substitutions that refer to each other in the order of the keys", func(t *testing.T) {
		parseRepeatedly(t, "a = ${?b} 1\nb = ${?a} 2", &Config{Object{"a": String(" 2 1"), "b": String(" 2")}})
		parseRepeatedly(t, "a = x ${?b}\nb = 9\nb = ${?a} y", &Config{Object{"a": String("x  y"), "b": String(" y")}})
	})

	t.Run("resolve the optional self-references in all of the definitions of a key", func(t *testing.T) {
		parseRepeatedly(t, "a = ${?a}\na = ${?a} { b = 1 }\na = ${?a}", &Config{Object{"a": Object{"b": Int(1)}}})
		parseRepeatedly(t, "a = ${?a.b}\na = ${?a.c}\na = ${?a.d}", &Config{Object{}})
	})

	t.Run("resolve a key with hundreds of definitions that refer to the previous one", func(t *testing.T) {
		input, expected := "a = []", Array{}
		for i := 0; i < 500; i++ {
			input += fmt.Sprintf("\na += %d", i)
			expected = append(expected, Int(i))
		}

		got, err := ParseString(input)
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": expected}})
	})

	t.Run("resolve an object that many of its fields refer to in linear time", func(t *testing.T) {
		input := "a { b = 1, b = ${?a} }"
		for i := 0; i < 100; i++ {
			input += fmt.Sprintf("\na.k%d = ${?a}", i)
		}

		var got *Config

		done := make(chan error, 1)
		go func() {
			var err error
			got, err = ParseString(input)
			done <- err
		}()

		select {
		case err := <-done:
			assertNoError(t, err)
			assertDeepEqual(t, got.GetRoot(), Object{"a": Object{"b": Object{"b": Int(1)}}})
		case <-time.After(10 * time.Second):
			t.Fatal("parsing an object that 100 of its fields refer to did not finish in 10 seconds")
		}
	})
}

func TestDuplicateKeysWithSubstitutions(t *testing.T) {
	t.Run("override the earlier substitution with the later one", func(t *testing.T) {
		got, err := ParseString("a = 1\nb = 2\nc = ${a}\nc = ${b}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1), "b": Int(2), "c": Int(2)}})
	})

	t.Run("override the earlier optional substitution with the later one if both are resolved", func(t *testing.T) {
		t.Setenv("TEST_ENV_A", "one")
		t.Setenv("TEST_ENV_B", "two")
		got, err := ParseString("h = ${?TEST_ENV_A}\nh = ${?TEST_ENV_B}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"h": String("two")}})
	})

	t.Run("keep the earlier substitution if the later optional substitution is unresolved", func(t *testing.T) {
		got, err := ParseString("a = 1\nc = ${a}\nc = ${?nonExisting}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1), "c": Int(1)}})
	})

	t.Run("merge the objects that the substitutions resolve to", func(t *testing.T) {
		got, err := ParseString("x = { a = 1 }\ny = { b = 2 }\nc = ${x}\nc = ${y}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"x": Object{"a": Int(1)},
			"y": Object{"b": Int(2)},
			"c": Object{"a": Int(1), "b": Int(2)},
		}})
	})

	t.Run("override an object with a later substitution that resolves to a non-object value", func(t *testing.T) {
		got, err := ParseString("a = { c = 1 }\na = ${?p}\np = str")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("str"), "p": String("str")}})
	})

	t.Run("merge a later substitution that resolves to an object into the earlier object", func(t *testing.T) {
		got, err := ParseString("a = { c = 1 }\na = ${p}\np = { d = 2 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"c": Int(1), "d": Int(2)}, "p": Object{"d": Int(2)}}})
	})

	t.Run("override an earlier substitution that resolves to a non-object value with a later object", func(t *testing.T) {
		got, err := ParseString("s = str\na = ${s}\na = { d = 1 }")
		assertNoError(t, err)
		assertDeepEqual(t, got.GetRoot(), Object{"s": String("str"), "a": Object{"d": Int(1)}})
	})

	t.Run("merge a later object into an earlier substitution that resolves to an object", func(t *testing.T) {
		got, err := ParseString("o = { c = 1 }\nx = 5\na = ${o}\na = { d = ${x} }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"o": Object{"c": Int(1)},
			"x": Int(5),
			"a": Object{"c": Int(1), "d": Int(5)},
		}})
	})

	t.Run("merge a later substitution that resolves to an object into the earlier object after an unresolved optional override", func(t *testing.T) {
		got, err := ParseString("a = { y = 1 }\na = ${?nonExisting}\na = ${z}\nz = { w = 1 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"y": Int(1), "w": Int(1)}, "z": Object{"w": Int(1)}}})
	})

	t.Run("merge a later substitution concatenated with an object on the same line into the earlier object", func(t *testing.T) {
		got, err := ParseString("a = { c = 1 }\na = ${x} { d = 2 }\nx = { e = 3 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"c": Int(1), "d": Int(2), "e": Int(3)}, "x": Object{"e": Int(3)}}})
	})

	t.Run("merge a later substitution concatenated with an object on the same line into the earlier substitution", func(t *testing.T) {
		got, err := ParseString("x = { e = 3 }\na = ${x}\na = ${x} { d = 2 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"d": Int(2), "e": Int(3)}, "x": Object{"e": Int(3)}}})
	})

	t.Run("override the earlier substitution with a later string concatenation that starts with a substitution", func(t *testing.T) {
		got, err := ParseString("x = p\ny = q\na = ${x}\na = ${y} suffix")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"x": String("p"), "y": String("q"), "a": String("q suffix")}})
	})

	t.Run("override the earlier value with a later string concatenation that starts with an unresolved optional substitution", func(t *testing.T) {
		got, err := ParseString("a = default\na = ${?nonExisting} suffix")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String(" suffix")}})
	})

	t.Run("keep the earlier value if it is overridden with a concatenation of unresolved optional substitutions", func(t *testing.T) {
		got, err := ParseString("b = 1\nb = ${?nonExisting1}${?nonExisting2}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"b": Int(1)}})
	})

	t.Run("merge a later object into an earlier concatenation of a substitution and an object", func(t *testing.T) {
		got, err := ParseString("d = { host = h, port = 80 }\nx = ${d} { port = 8080 }\nx = { timeout = 5 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"d": Object{"host": String("h"), "port": Int(80)},
			"x": Object{"host": String("h"), "port": Int(8080), "timeout": Int(5)},
		}})
	})

	t.Run("merge a later object into the earlier object after an unresolved optional override", func(t *testing.T) {
		got, err := ParseString("server = { host = localhost }\nserver = ${?nonExisting}\nserver = { port = 80 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"server": Object{"host": String("localhost"), "port": Int(80)}}})
	})

	t.Run("merge a later object into an earlier optional override that resolves to an object", func(t *testing.T) {
		got, err := ParseString("a = 1\na = ${?x}\na = { b = 1 }\nx = { c = 2 }")
		assertNoError(t, err)
		assertDeepEqual(t, got.GetRoot(), Object{"a": Object{"b": Int(1), "c": Int(2)}, "x": Object{"c": Int(2)}})
	})

	t.Run("override an earlier string concatenation with a later object", func(t *testing.T) {
		got, err := ParseString("x = 5\na = foo ${x}\na = { b = 1 }")
		assertNoError(t, err)
		assertDeepEqual(t, got.GetRoot(), Object{"x": Int(5), "a": Object{"b": Int(1)}})
	})

	t.Run("merge a path expression into an earlier substitution that resolves to an object", func(t *testing.T) {
		got, err := ParseString("defaults = { timeout = 5, retries = 3 }\nx = ${defaults}\nx.timeout = 10\nx.delay = 1")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"defaults": Object{"timeout": Int(5), "retries": Int(3)},
			"x":        Object{"timeout": Int(10), "retries": Int(3), "delay": Int(1)},
		}})
	})

	t.Run("merge an object block into an earlier substitution that resolves to an object", func(t *testing.T) {
		got, err := ParseString("defaults = { timeout = 5, retries = 3 }\nx = ${defaults}\nx { timeout = 10 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"defaults": Object{"timeout": Int(5), "retries": Int(3)},
			"x":        Object{"timeout": Int(10), "retries": Int(3)},
		}})
	})

	t.Run("resolve a path expression to an object if the earlier substitution is unresolved", func(t *testing.T) {
		got, err := ParseString("x = ${?nonExisting}\nx.k = 1")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"x": Object{"k": Int(1)}}})
	})

	t.Run("merge a nested object block into an earlier nested substitution that resolves to an object", func(t *testing.T) {
		got, err := ParseString("a { b = ${x} }\na { b { c = 1 } }\nx = { d = 2 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"b": Object{"c": Int(1), "d": Int(2)}}, "x": Object{"d": Int(2)}}})
	})

	t.Run("merge a later object concatenation in another block of the same object into the earlier object", func(t *testing.T) {
		got, err := ParseString("p { k = { c = 1 } }\np { k = { d = 2 } ${x} }\nx = { e = 3 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"p": Object{"k": Object{"c": Int(1), "d": Int(2), "e": Int(3)}}, "x": Object{"e": Int(3)}}})
	})

	t.Run("apply the definitions of a key in a later block of the same object on top of its earlier value", func(t *testing.T) {
		got, err := ParseString("p { k = { c = 1 } }\np {\n  k = { d = 2 }\n  k = ${?nonExisting}\n}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"p": Object{"k": Object{"c": Int(1), "d": Int(2)}}}})
	})
}

func TestObjectsAfterOtherValuesOfTheKey(t *testing.T) {
	const xy = "\nx { c { d { e = 1 }, f { e = 1 } }, k = 3 }\ny { n = 4 }"

	for input, want := range map[string]Object{
		"b { c { d = 1 }, k = 3 }\nb { c = null, c { m = 2 } }":             {"c": Object{"m": Int(2)}, "k": Int(3)},
		"b { c { d = 1 } }\nb { c = 5, c { m = 2 } }\nb { c { n = 4 } }":    {"c": Object{"m": Int(2), "n": Int(4)}},
		"b { c { d { e = 1 } } }\nb { c { d = [1], d { m = 2 } } }":         {"c": Object{"d": Object{"m": Int(2)}}},
		"b { a { d = 1 } }\nb { include \"testdata/a.conf\", a { m = 2 } }": {"a": Object{"m": Int(2)}},
		"b = { c { d = 1 } } { c = null, c { m = 2 } }":                     {"c": Object{"m": Int(2)}},

		"b = ${x} { c = null, c { m = 2 } }" + xy:                                               {"c": Object{"m": Int(2)}, "k": Int(3)},
		"b = ${x} { n = 4 } { c = null, c { m = 2 } }" + xy:                                     {"c": Object{"m": Int(2)}, "k": Int(3), "n": Int(4)},
		"b = ${x}\nb { c = null, c { m = 2 } }" + xy:                                            {"c": Object{"m": Int(2)}, "k": Int(3)},
		"b = ${x}\nb { n = 4 } { c = null, c { m = 2 } }" + xy:                                  {"c": Object{"m": Int(2)}, "k": Int(3), "n": Int(4)},
		"b = ${x}\nb { c { n = 4 } }\nb { c = null, c { m = 2 } }" + xy:                         {"c": Object{"m": Int(2)}, "k": Int(3)},
		"b = ${x}\nb = ${?nonExisting} { c = null, c { m = 2 } }" + xy:                          {"c": Object{"m": Int(2)}, "k": Int(3)},
		"a = ${x}\na { c = null, c { m = 2 } }\nb = ${a}\nb { c { n = 4 } }" + xy:               {"c": Object{"m": Int(2), "n": Int(4)}, "k": Int(3)},
		"a { b { c { n = 4 } } }\na { b = ${x}, b { c = null, c { m = 2 } } }\nb = ${a.b}" + xy: {"c": Object{"m": Int(2)}, "k": Int(3)},

		"b = ${x}\nb { c = ${y}, c { d = null, d { m = 2 } } }" + xy:                                         {"c": Object{"d": Object{"m": Int(2)}, "f": Object{"e": Int(1)}, "n": Int(4)}, "k": Int(3)},
		"b = ${x}\nb { c { d = null, d { m = 2 } }, c = ${y} }" + xy:                                         {"c": Object{"d": Object{"m": Int(2)}, "f": Object{"e": Int(1)}, "n": Int(4)}, "k": Int(3)},
		"b = ${x}\nb = { c { d = null, d { m = 2 } } } ${?nonExisting} { c { f = null, f { m = 2 } } }" + xy: {"c": Object{"d": Object{"m": Int(2)}, "f": Object{"m": Int(2)}}, "k": Int(3)},
		"b = ${x}\nb = { c = null, c { m = 2 } } ${?nonExisting} { c { d = null, d { n = 4 } } }" + xy:       {"c": Object{"d": Object{"n": Int(4)}, "m": Int(2)}, "k": Int(3)},

		// a self-reference in the new definition finds the earlier object
		"b = ${x}\nb = ${b} { c = null, c { m = ${b.c.d.e} } }" + xy: {"c": Object{"m": Int(1)}, "k": Int(3)},
		// ${x.k} is not an object, so nothing of { d = null, d { m = 2 } } is left
		"b = ${y}\nb { c { d = null, d { m = 2 } }, c = ${x.k}, c { m = 2 } }" + xy: {"c": Object{"m": Int(2)}, "n": Int(4)},

		// values that are only known not to be objects after the resolution
		"b = ${x}\nb { c = ${x.k}, c { m = 2 } }" + xy:                     {"c": Object{"m": Int(2)}, "k": Int(3)},
		"b { c { d = 1 } }\nb = { c = 5 } ${?nonExisting} { c { m = 2 } }": {"c": Object{"m": Int(2)}},
		"b { l = [{ c = ${x.k}, c { m = 2 } }, ${b.o}], o { c = 5, c { n = 4 } } }" + xy: {
			"l": Array{Object{"c": Object{"m": Int(2)}}, Object{"c": Object{"n": Int(4)}}}, "o": Object{"c": Object{"n": Int(4)}},
		},
	} {
		t.Run("not merge an object into the earlier ones if the key has another value in between: "+input, func(t *testing.T) {
			got, err := ParseString(input)
			assertNoError(t, err)
			assertDeepEqual(t, got.GetObject("b"), want)
		})
	}

	merged := Object{"c": Object{"d": Object{"e": Int(1)}, "f": Object{"e": Int(1)}, "m": Int(2), "n": Int(4)}, "k": Int(3)}

	for input, want := range map[string]Object{
		"b = ${x}\nb { c = ${y}, c { m = 2 } }" + xy:                                    merged,
		"b = ${x}\nb { c { m = 2 }, c = ${y} }" + xy:                                    merged,
		"b { c { m = 2 } }\nb = ${a}\na { c = null, c { n = 4 } }":                      {"c": Object{"m": Int(2), "n": Int(4)}},
		"b = ${a} { k { m = 2 } }\na { k = 3, c = null, c { n = 4 } }":                  {"c": Object{"n": Int(4)}, "k": Object{"m": Int(2)}},
		"b = ${z.c}\nz = ${a} ${d}\na { c = 5, c { m = 2 } }\nd { c = 5, c { n = 4 } }": {"m": Int(2), "n": Int(4)},
	} {
		t.Run("merge an object into the earlier ones if the key has no other value in between: "+input, func(t *testing.T) {
			got, err := ParseString(input)
			assertNoError(t, err)
			assertDeepEqual(t, got.GetObject("b"), want)
		})
	}
}

func TestErrorsInReplacedValues(t *testing.T) {
	const others = "\nfive { c = 5 }\nnone { c = null }\nobject { c { m = 2 } }\no { k = 3 }"

	for input, want := range map[string]Object{
		// c += 1 finds the later value of c, which is not an array
		"b = ${five}\nb { c += 1 }\nb { c = 5 }":          {"c": Int(5)},
		"b { c += 1 }\nb = ${five}":                       {"c": Int(5)},
		"b { c += 1 }\nb = ${?nonExisting}\nb { c = 5 }":  {"c": Int(5)},
		"b { c += 1 }\nb = ${five} { c { m = 2 } }":       {"c": Object{"m": Int(2)}},
		"b.c += 1\nb = { c = 5 } ${o}":                    {"c": Int(5), "k": Int(3)},
		"b = ${o}\nb { c += 1, d = 4 }\nb { c = null }":   {"c": null, "d": Int(4), "k": Int(3)},
		"b = ${o} { c += 1, d = 4 }\nb = ${none}":         {"c": null, "d": Int(4), "k": Int(3)},
		"b { c { d += 1, e = 4 } }\nb = ${o} { c.d = 5 }": {"c": Object{"d": Int(5), "e": Int(4)}, "k": Int(3)},

		"b { c = ${o} text, d = 4 }\nb = ${five}":         {"c": Int(5), "d": Int(4)},
		"b { c = ${nonExisting}, d = 4 }\nb = ${five}":    {"c": Int(5), "d": Int(4)},
		"b { c = [${nonExisting}] }\nb = ${none}":         {"c": null},
		"b { c { m = ${nonExisting} } }\nb = ${five}":     {"c": Int(5)},
		"b = { c = ${nonExisting} } ${five} ${object}":    {"c": Object{"m": Int(2)}},
		"b { c = ${nonExisting} }\nb = ${b} { c = null }": {"c": null},
		"b { c { d = ${b} } }\nb = ${five}":               {"c": Int(5)},
	} {
		t.Run("ignore an error in a value that a later one replaces: "+input, func(t *testing.T) {
			got, err := ParseString(input + others)
			assertNoError(t, err)
			assertDeepEqual(t, got.GetObject("b"), want)

			found := Array{want["c"]}
			if object, ok := want["c"].(Object); ok && object["m"] != nil {
				found = append(found, object["m"])
			}

			// a is resolved before b, and r after it
			got, err = ParseString(input + others + "\na = [${b.c}, ${?b.c.m}]\nr = [${b.c}, ${?b.c.m}]")
			assertNoError(t, err)
			assertDeepEqual(t, got.GetObject("b"), want)
			assertDeepEqual(t, got.GetArray("a"), found)
			assertDeepEqual(t, got.GetArray("r"), found)
		})
	}

	t.Run("ignore an error in a value of an array at the root that a later one replaces", func(t *testing.T) {
		got, err := ParseString("[{ b { c = ${nonExisting} }, b = ${?nonExisting} { c = 5 } }]")
		assertNoError(t, err)
		assertDeepEqual(t, got.GetRoot(), Array{Object{"b": Object{"c": Int(5)}}})
	})

	unresolved := errors.New("could not resolve substitution: ${nonExisting} to a value")

	for input, want := range map[string]error{
		// an object does not replace the values before it, it is merged into them if they are objects
		"b { c = ${nonExisting} }\nb = ${object}":        unresolved,
		"b { c { m = 1, n = [1] ${o} } }\nb = ${object}": invalidConcatenationError(),
		"b { c { n = ${b} } }\nb = ${object}":            errors.New("detected substitution cycle: ${b}"),

		// another key has the same value
		"b = ${x}\nb { c = 5 }\nx { c = ${nonExisting} }":               unresolved,
		"b { c = ${nonExisting} }\nb = ${b} { c = 5, d = ${b.c} text }": unresolved,

		"b { c = 5, d = [1, { c = ${nonExisting} }] }":                    unresolved,
		"b { c = ${nonExisting} }\nb = ${five}\nx { c = ${nonExisting} }": unresolved,
	} {
		t.Run("return an error in a value that no later one replaces: "+input, func(t *testing.T) {
			for _, reference := range []string{"", "\na = ${?b.c}", "\na = ${?b.c.m}", "\nr = ${?b.c.m}"} {
				got, err := ParseString(input + others + reference)
				assertError(t, err, want)
				assertNil(t, got)
			}
		})
	}

	t.Run("return the error of the first key if more than one has an error", func(t *testing.T) {
		for i := 0; i < 50; i++ {
			_, err := ParseString("b { c = ${nonExisting}, d = ${alsoNonExisting} }")
			assertError(t, err, unresolved)
		}
	})
}

func TestSubstitutionPathsThroughUnresolvedValues(t *testing.T) {
	// the inputs are parsed repeatedly, as the result must not depend on the random order of the map iteration
	parseRepeatedly := func(t *testing.T, input string, expected *Config) {
		t.Helper()
		for i := 0; i < 50; i++ {
			got, err := ParseString(input)
			assertNoError(t, err)
			assertDeepEqual(t, got.GetRoot(), expected.GetRoot())
		}
	}

	t.Run("resolve a path through a substitution", func(t *testing.T) {
		parseRepeatedly(t, "a = ${b}\nb = { c = 1 }\nx = ${a.c}", &Config{Object{
			"a": Object{"c": Int(1)},
			"b": Object{"c": Int(1)},
			"x": Int(1),
		}})
	})

	t.Run("resolve a path through a chain of substitutions", func(t *testing.T) {
		parseRepeatedly(t, "a = ${b}\nb = ${c}\nc = { d = { e = 1 } }\nx = ${a.d.e}", &Config{Object{
			"a": Object{"d": Object{"e": Int(1)}},
			"b": Object{"d": Object{"e": Int(1)}},
			"c": Object{"d": Object{"e": Int(1)}},
			"x": Int(1),
		}})
	})

	t.Run("resolve a path through a concatenation of a substitution and an object", func(t *testing.T) {
		parseRepeatedly(t, "defaults = { timeout = 5 }\nservice = ${defaults} { port = 80 }\nclient.port = ${service.port}\nclient.timeout = ${service.timeout}", &Config{Object{
			"defaults": Object{"timeout": Int(5)},
			"service":  Object{"timeout": Int(5), "port": Int(80)},
			"client":   Object{"timeout": Int(5), "port": Int(80)},
		}})
	})

	t.Run("resolve a reference to an inherited field inside the object that inherits it", func(t *testing.T) {
		parseRepeatedly(t, "base = { host = h, port = 1 }\nservice = ${base} { port = 2, url = ${service.host}\":\"${service.port} }", &Config{Object{
			"base":    Object{"host": String("h"), "port": Int(1)},
			"service": Object{"host": String("h"), "port": Int(2), "url": String("h:2")},
		}})
	})

	t.Run("resolve a reference to an inherited field from a path expression of the object that inherits it", func(t *testing.T) {
		parseRepeatedly(t, "base = { host = h }\nservice = ${base}\nservice.url = ${service.host}", &Config{Object{
			"base":    Object{"host": String("h")},
			"service": Object{"host": String("h"), "url": String("h")},
		}})
	})

	t.Run("resolve a path through a field overridden with an unresolved optional substitution", func(t *testing.T) {
		parseRepeatedly(t, "a = { c = 1 }\na = ${?nonExisting}\nx = ${a.c}", &Config{Object{"a": Object{"c": Int(1)}, "x": Int(1)}})
	})

	t.Run("omit an optional path that goes through an object overridden with a non-object value", func(t *testing.T) {
		parseRepeatedly(t, "a = { c = 1 }\na = ${s}\ns = str\nx = ${?a.c}", &Config{Object{"a": String("str"), "s": String("str")}})
	})

	t.Run("omit an optional path that goes through an object that another value and then a new object replaced", func(t *testing.T) {
		x := Object{"c": Object{"d": Int(1)}, "k": Int(3)}
		found := Array{Object{"m": Int(2)}, Int(2), Int(3)}

		parseRepeatedly(t, "x { c { d = 1 }, k = 3 }\nb = ${x}\nb { c = null, c { m = 2 }, r = [${b.c}, ${b.c.m}, ${?b.c.d}, ${b.k}] }", &Config{Object{
			"x": x, "b": Object{"c": Object{"m": Int(2)}, "k": Int(3), "r": found},
		}})
		parseRepeatedly(t, "x { c { d = 1 }, k = 3 }\nb = ${x} { c = null, c { m = 2 } }\nr = [${b.c}, ${b.c.m}, ${?b.c.d}, ${b.k}]", &Config{Object{
			"x": x, "b": Object{"c": Object{"m": Int(2)}, "k": Int(3)}, "r": found,
		}})
		parseRepeatedly(t, "x { c { d = 1 }, k = 3 }\nb = ${x} { c = null, c { m = 2 } } ${y}\nr = ${b.c}\ny { c { n = 4 } }", &Config{Object{
			"x": x, "y": Object{"c": Object{"n": Int(4)}},
			"b": Object{"c": Object{"m": Int(2), "n": Int(4)}, "k": Int(3)}, "r": Object{"m": Int(2), "n": Int(4)},
		}})
	})

	for input, c := range map[string]Value{
		"b = ${x}\nb.c = 5":                                     Int(5),
		"b = ${x}\nb.c = null":                                  null,
		"b = ${x}\nb.c = text":                                  String("text"),
		"b = ${x}\nb.c = [5]":                                   Array{Int(5)},
		"b = ${x}\nb.c = ${five}":                               Int(5),
		"b = ${x} { c = 5 }":                                    Int(5),
		"b = ${z}\nz = ${x}\nb.c = 5":                           Int(5),
		"b = ${x}\nb.c = ${five}\nb.c { m = 2 }":                Object{"m": Int(2)},
		"b = ${x} { c = ${five} } { c { m = 2 } }":              Object{"m": Int(2)},
		"b = ${x}\nb = { c = null } ${y}":                       Object{"n": Int(4)},
		"b = ${x}\nb = ${b} { c = null } ${y}":                  Object{"n": Int(4)},
		"b = ${x}\nb = ${z}\nz { c = null, c { m = 2 } }":       Object{"d": Int(1), "m": Int(2)},
		"b = ${y}\nb = ${z}\nz = ${w} { c { m = 2 } }\nw.c = 5": Object{"m": Int(2), "n": Int(4)},
		"b = ${x} { c { m = 2 } }":                              Object{"d": Int(1), "m": Int(2)},
		"b = ${x}\nb = ${y} { c { m = 2 } }":                    Object{"d": Int(1), "m": Int(2), "n": Int(4)},
		"b = ${z}\nz = ${x}\nz = ${y}":                          Object{"d": Int(1), "n": Int(4)},
		"b = ${z}\nz = ${x}\nz = ${z} ${y}":                     Object{"d": Int(1), "n": Int(4)},
		"b = ${z}\nz = ${x}\nz = ${?nonExisting}":               Object{"d": Int(1)},
		"b = ${z}\nz = ${?nonExisting}${x}":                     Object{"d": Int(1)},
		"b = ${z}\nz = ${?w} { c { m = 2 } }\nw = ${?z}":        Object{"m": Int(2)},
		"b = ${?z} { c { d = 1 } }\nz = ${?b} { c { m = 2 } }":  Object{"d": Int(1), "m": Int(2)},
		"b = { c { d = 1 } } ${?z}\nz = { c { m = 2 } } ${?b}":  Object{"d": Int(1), "m": Int(2)},
	} {
		t.Run("find the same values before and after the keys on the path are resolved: "+input, func(t *testing.T) {
			found := Array{c}
			for _, key := range []string{"d", "m", "n"} {
				if object, ok := c.(Object); ok && object[key] != nil {
					found = append(found, object[key])
				}
			}

			// a is resolved before b, and r after it
			const references = "[${b.c}, ${?b.c.d}, ${?b.c.m}, ${?b.c.n}]"
			got, err := ParseString(input + "\na = " + references + "\nr = " + references + "\nx { c { d = 1 } }\ny { c { n = 4 } }\nfive = 5")
			assertNoError(t, err)
			assertDeepEqual(t, got.Get("b.c"), c)
			assertDeepEqual(t, got.GetArray("a"), found)
			assertDeepEqual(t, got.GetArray("r"), found)
		})
	}

	for _, input := range []string{
		"b = ${?nonExisting}",
		"b = ${?z}\nz = ${?nonExisting}${?nonExisting}",
		"b { c = 1 }\nb = ${?nonExisting} ${?nonExisting}",
		"b { c = 1 }\nb = ${z}\nz = text",
		"b = ${nonExisting}\nb = ${z}\nz = text",
		"b = ${TEST_ENV}",
		"b { c = 1 }\nb = ${?TEST_ENV}\nTEST_ENV = ${?nonExisting}${?nonExisting}",
	} {
		t.Run("omit an optional path that goes through a value other than an object: "+input, func(t *testing.T) {
			t.Setenv("TEST_ENV", "test")
			got, err := ParseString(input + "\nA = ${?b.c}\nr = ${?b.c}")
			assertNoError(t, err)
			assertNil(t, got.Get("A"))
			assertNil(t, got.Get("r"))
		})
	}

	t.Run("resolve an optional path through an object that contains itself", func(t *testing.T) {
		parseRepeatedly(t, "a = ${?b.d.d.d}\nb { d = ${?b} }\nb { d.d { d = 1 } }", &Config{Object{
			"a": Int(1),
			"b": Object{"d": Object{"d": Object{"d": Int(1)}}},
		}})
	})

	t.Run("resolve an optional path through a substitution inside an array", func(t *testing.T) {
		parseRepeatedly(t, "arr = [${?b.c}]\nb = ${d}\nd = { c = 1 }\nx = ${arr}", &Config{Object{
			"arr": Array{Int(1)},
			"b":   Object{"c": Int(1)},
			"d":   Object{"c": Int(1)},
			"x":   Array{Int(1)},
		}})
	})

	for input, path := range map[string]string{
		"b = ${nonExisting}":                                    "nonExisting",
		"b { c = 1 }\nb = ${nonExisting}":                       "nonExisting",
		"b = { c = 1 } ${nonExisting}":                          "nonExisting",
		"b = ${x}\nx { c = ${nonExisting} }":                    "nonExisting",
		"b { c = ${nonExisting} }\nb = ${x}\nx { c { d = 1 } }": "nonExisting",
		"b = ${x}\nb.c = 5\nx { c { d = 1 } }":                  "b.c.d",
	} {
		t.Run("return an error if a required path cannot be resolved: "+input, func(t *testing.T) {
			for _, key := range []string{"a", "r"} {
				got, err := ParseString(input + "\n" + key + " = ${b.c.d}")
				assertError(t, err, errors.New("could not resolve substitution: ${"+path+"} to a value"))
				assertNil(t, got)
			}
		})
	}

	t.Run("return an error if the substitutions of a path refer to each other", func(t *testing.T) {
		for _, input := range []string{
			"a = ${b}\nb = ${a}\nx = ${a.c}",
			"a = ${b.c}\nb = ${x}\nx = ${b}",
			"a = ${b.c}\nb = ${x}\nx = ${y}\ny = ${x}",
			"a = ${b.c}\nb = { c = 1 } ${x}\nx.c = ${b.c}",
		} {
			got, err := ParseString(input)
			if err == nil || !strings.HasPrefix(err.Error(), "detected substitution cycle: ") {
				t.Fatalf("expected a substitution cycle error, got: %v", err)
			}
			assertNil(t, got)
		}
	})
}

func TestSubstitutionPathsWithQuotedKeys(t *testing.T) {
	t.Run("resolve the keys of the quoted parts of a path with their periods", func(t *testing.T) {
		got, err := ParseString("\"a.b\" = x\nc.\"d.e\".f = 1\ngh = 2\nx = ${\"a.b\"}\ny = ${c.\"d.e\".f}\nz = ${g\"h\"}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"a.b": String("x"),
			"c":   Object{"d.e": Object{"f": Int(1)}},
			"gh":  Int(2),
			"x":   String("x"),
			"y":   Int(1),
			"z":   Int(2),
		}})
	})

	t.Run("resolve a self-reference with a quoted key", func(t *testing.T) {
		got, err := ParseString("\"a.b\" = x\n\"a.b\" = ${\"a.b\"}y")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a.b": String("xy")}})
	})

	t.Run("resolve a quoted path to the environment variable", func(t *testing.T) {
		t.Setenv("TEST_ENV", "test")
		got, err := ParseString("x = ${\"TEST_ENV\"}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"x": String("test")}})
	})

	t.Run("return an error for a quoted key that is not in the config", func(t *testing.T) {
		got, err := ParseString("a { b = 1 }\nx = ${\"a.b\"}")
		assertError(t, err, errors.New("could not resolve substitution: ${\"a.b\"} to a value"))
		assertNil(t, got)
	})
}

func TestValuesReferredToMoreThanOnce(t *testing.T) {
	t.Run("resolve, copy and merge a chain of values that refer to the previous one twice in linear time", func(t *testing.T) {
		for _, format := range []string{"a%d = [${a%d}, ${a%d}]", "a%d = { l = ${a%d}, r = ${a%d} }", "a%d = ${a%d} { k = ${a%d} }"} {
			input := "a0 = { x = [1, ${?nonExisting}], y = null, y { z = 1 } }"
			for i := 1; i <= 40; i++ {
				input += "\n" + fmt.Sprintf(format, i, i-1, i-1)
			}

			// each value is twice the size of the previous one as a tree, walking it as a tree would never finish
			done := make(chan error, 1)
			go func() {
				config, err := ParseString(input)
				if err == nil {
					_, err = config.WithFallback(config).Resolve()
				}
				if err == nil {
					// a is resolved first, and looks back to its previous value while the chain is resolved
					var unresolved *Config
					if unresolved, err = ParseStringUnresolved("a = 1\na = ${a40}"); err == nil {
						_, err = unresolved.WithFallback(config).Resolve()
					}
				}
				if err == nil {
					var unresolved *Config
					if unresolved, err = ParseStringUnresolved("a40 = ${?nonExisting}"); err == nil {
						_, err = config.WithFallback(unresolved).Resolve()
					}
				}
				if err == nil {
					// the object x overrides the array x in each place of a0
					var current *Config
					if current, err = ParseString(strings.Replace(input, "x = [1, ${?nonExisting}]", "x { z = 1 }", 1)); err == nil {
						_, err = current.WithFallback(config).Resolve()
					}
				}
				if err == nil {
					// all values are checked for errors after one is ignored
					_, err = ParseString(input + "\nb { c = ${nonExisting} }\nb = { c = 5 } ${a0}")
				}
				done <- err
			}()

			select {
			case err := <-done:
				assertNoError(t, err)
			case <-time.After(10 * time.Second):
				t.Fatalf("parsing and resolving a chain of 40 values did not finish in 10 seconds: %q", format)
			}
		}
	})

	t.Run("resolve the values that an array refers to more than once", func(t *testing.T) {
		got, err := ParseString("a0 = [1, ${?nonExisting}]\na1 = [${a0}, ${a0}]\na2 = [${a1}, ${a1}]")
		assertNoError(t, err)
		a1 := Array{Array{Int(1)}, Array{Int(1)}}
		assertDeepEqual(t, got, &Config{Object{"a0": Array{Int(1)}, "a1": a1, "a2": Array{a1, a1}}})
	})

	t.Run("not modify an object that a concatenation refers to more than once when merging objects into it", func(t *testing.T) {
		got, err := ParseString("a = { c = { x = 1 } }\nb = ${a} { k = ${a} } { c { y = 1 } }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"a": Object{"c": Object{"x": Int(1)}},
			"b": Object{"c": Object{"x": Int(1), "y": Int(1)}, "k": Object{"c": Object{"x": Int(1)}}},
		}})
	})
}

func TestComments(t *testing.T) {
	for _, comment := range []string{"# comment ", "# comment\t", "# comment\r", "// comment \r", "# ", "#\r", "# it`s", "# it's ", "# say \"hi", "# x\ry = 1"} {
		t.Run(fmt.Sprintf("parse the lines that follow the comment %q", comment), func(t *testing.T) {
			got, err := ParseString(strings.ReplaceAll("#\na = 1 #\nb = [ #\n2, #\n3 #\n4]\nc { #\nd = #\n5\n}", "#", comment))
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{Object{"a": Int(1), "b": Array{Int(2), Int(3), Int(4)}, "c": Object{"d": Int(5)}}})
		})
	}

	t.Run("parse a file with Windows line endings", func(t *testing.T) {
		got, err := ParseString("# comment\r\na = 1 # comment\r\nb {\r\n  // comment\r\n  c = x y\r\n}\r\n")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1), "b": Object{"c": String("x y")}}})
	})

	for input, want := range map[string]Value{
		"# comment\n{ a = 1 }":                       Object{"a": Int(1)},
		"\n// comment\n\n  # comment\n{\n  a = 1\n}": Object{"a": Int(1)},
		"{ a = 1 } # comment":                        Object{"a": Int(1)},
		"{ a = 1 }// comment\n\n# comment\n":         Object{"a": Int(1)},
		"# comment\n{} # comment":                    Object{},
		"# comment\n[1] # comment\n":                 Array{Int(1)},
	} {
		t.Run("skip the comments around the root: "+input, func(t *testing.T) {
			got, err := ParseString(input)
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{want})
		})
	}

	for input, want := range map[string]Object{
		"a # comment\n= 1 b":                       {"a": String("1 b")},
		"{ \"a\"// comment\n: 1 }":                 {"a": Int(1)},
		"a # comment\n+= 1":                        {"a": Array{Int(1)}},
		"a.b # comment\n\n  // comment\n{ c = 1 }": {"a": Object{"b": Object{"c": Int(1)}}},
		"1.5 # comment\n= 1":                       {"1": Object{"5": Int(1)}},
	} {
		t.Run("skip the comments between a key and its separator or object: "+input, func(t *testing.T) {
			got, err := ParseString(input)
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{want})
		})
	}

	for input, want := range map[string]error{
		"# comment\n{ a = 1 } # comment\nb = 2": invalidObjectError("invalid token b", 3, 1),
		"[1] # comment\nb = 2":                  invalidArrayError("invalid token b", 2, 1),
		"a # comment\nb = 1":                    invalidKeyValueSeparatorError("a", "b", 2, 1),
		"a # comment\n.b = 1":                   leadingPeriodError(2, 1),
	} {
		t.Run("return an error for the text after a comment: "+input, func(t *testing.T) {
			got, err := ParseString(input)
			assertError(t, err, want)
			assertNil(t, got)
		})
	}

	t.Run("parse the object if a comment contains the '//' characters", func(t *testing.T) {
		got, err := ParseString("key: {\n    # //\n    name: {\n        name: value\n    }\n}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"key": Object{"name": Object{"name": String("value")}}}})
	})

	t.Run("parse all of the fields if a comment contains a go style block comment", func(t *testing.T) {
		got, err := ParseString("a = 1\n# /* embedded comment */\nb = 2")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1), "b": Int(2)}})
	})

	t.Run("parse the lines starting with '//' as comments", func(t *testing.T) {
		got, err := ParseString("a = 1\n// this is a comment\nb = 2")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1), "b": Int(2)}})
	})

	t.Run("parse the '//' comment at the end of a line", func(t *testing.T) {
		got, err := ParseString("a = 1 // this is a comment\nb = 2")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1), "b": Int(2)}})
	})

	t.Run("parse the '//' comment at the first line", func(t *testing.T) {
		got, err := ParseString("// this is a comment\na = 1")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1)}})
	})

	t.Run("parse the '//' comment adjacent to a value", func(t *testing.T) {
		got, err := ParseString("a = 1//comment\nb = 2")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1), "b": Int(2)}})
	})

	t.Run("terminate the unquoted string at the '//' comment", func(t *testing.T) {
		got, err := ParseString("a = foo // comment\nb = 2")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("foo"), "b": Int(2)}})
	})

	t.Run("parse the '//' comment inside an array", func(t *testing.T) {
		got, err := ParseString("a = [1, // comment\n2]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Int(1), Int(2)}}})
	})

	t.Run("parse the comment after a concatenated value inside an array", func(t *testing.T) {
		got, err := ParseString("a = [a b // comment\n]\nb = [1 2 # comment\n, c]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{String("a b")}, "b": Array{String("1 2"), String("c")}}})
	})

	t.Run("parse the consecutive comments inside an array", func(t *testing.T) {
		got, err := ParseString("a = [1, // comment\n# another comment\n2 // comment\n# another comment\n]\nb = [a b // comment\n// another comment\n]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Int(1), Int(2)}, "b": Array{String("a b")}}})
	})

	t.Run("parse the comment at the beginning of an array", func(t *testing.T) {
		got, err := ParseString("a = [ // comment\na b\n]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{String("a b")}}})
	})

	t.Run("parse the consecutive comments before a value", func(t *testing.T) {
		got, err := ParseString("a: # comment\n# another comment\n1")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1)}})
	})

	t.Run("parse the concatenated value after a comment", func(t *testing.T) {
		got, err := ParseString("a: # comment\nb c\nd = 1")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("b c"), "d": Int(1)}})
	})

	t.Run("parse the '//' comment before the closing parenthesis of an object", func(t *testing.T) {
		got, err := ParseString("a { b = 1\n// comment\n}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"b": Int(1)}}})
	})

	t.Run("keep the single '/' characters in unquoted strings", func(t *testing.T) {
		got, err := ParseString("path = /usr/local/bin")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"path": String("/usr/local/bin")}})
	})

	t.Run("keep the '//' characters inside quoted strings", func(t *testing.T) {
		got, err := ParseString(`url = "http://example.com" // comment`)
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"url": String("http://example.com")}})
	})

	t.Run("return an error for the go style block comments as they are not valid hocon comments", func(t *testing.T) {
		got, err := ParseString("a = 1 /* not a comment */\nb = 2")
		assertError(t, err, missingCommaError(1, 8))
		assertNil(t, got)
	})

	t.Run("return an error if a '//' comment is inside a substitution", func(t *testing.T) {
		got, err := ParseString("a = ${b // }")
		assertError(t, err, invalidSubstitutionError("comments are not allowed inside substitutions", 1, 9))
		assertNil(t, got)
	})
}

func TestKeysWithoutValue(t *testing.T) {
	t.Run("return an error if a key is followed by a comma instead of a separator", func(t *testing.T) {
		got, err := ParseString("id,is_enabled\n12,TRUE\n")
		assertError(t, err, invalidKeyValueSeparatorError("id", ",", 1, 3))
		assertNil(t, got)
	})

	t.Run("return the same error with and without a trailing newline at the end of the file", func(t *testing.T) {
		_, errWithNewline := ParseString("id,is_enabled\n12,TRUE\n")
		_, errWithoutNewline := ParseString("id,is_enabled\n12,TRUE")
		assertError(t, errWithoutNewline, errWithNewline)
	})

	t.Run("return an error if a key is followed by a value without a separator", func(t *testing.T) {
		got, err := ParseString("a 1")
		assertError(t, err, invalidKeyValueSeparatorError("a 1", "", 1, 4))
		assertNil(t, got)
	})

	t.Run("return an error if an object contains a key without a value", func(t *testing.T) {
		got, err := ParseString("{a}")
		assertError(t, err, invalidKeyValueSeparatorError("a", "}", 1, 3))
		assertNil(t, got)
	})

	t.Run("return an error if a key at the end of the file has no value", func(t *testing.T) {
		got, err := ParseString("a = 1\nb")
		assertError(t, err, invalidKeyValueSeparatorError("b", "", 2, 2))
		assertNil(t, got)
	})

	for input, want := range map[string]error{
		"a =":                 invalidValueError("expected a value, got: end of file", 1, 4),
		"a.b +=":              invalidValueError("expected a value, got: end of file", 1, 7),
		"a = 1\na = # todo\n": invalidValueError("expected a value, got: end of file", 3, 1),
	} {
		t.Run("return an error if a separator at the end of the file has no value: "+input, func(t *testing.T) {
			got, err := ParseString(input)
			assertError(t, err, want)
			assertNil(t, got)
		})
	}

	t.Run("return an error if a key is followed by a '+' without a '='", func(t *testing.T) {
		got, err := ParseString("a + 1")
		assertError(t, err, invalidKeyValueSeparatorError("a", "+", 1, 3))
		assertNil(t, got)
	})

	t.Run("return a missingCommaError if a value is followed by a non-concatenable value at the end of the file", func(t *testing.T) {
		got, err := ParseString("a:{b:1}bb")
		assertError(t, err, missingCommaError(1, 8))
		assertNil(t, got)
	})
}

func TestUnquotedValuesAndKeysWithDots(t *testing.T) {
	t.Run("parse the unquoted values and keys that contain dots", func(t *testing.T) {
		got, err := ParseString("key1 {\n  a = \"a\"\n  b = 2.2.0\n  c-f1.2g = \"ok\"\n}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"key1": Object{
			"a":    String("a"),
			"b":    String("2.2.0"),
			"c-f1": Object{"2g": String("ok")},
		}}})
		assertEquals(t, got.GetString("key1.c-f1.2g"), "ok")
	})

	t.Run("parse the unquoted string that starts with letters and ends with a dotted number", func(t *testing.T) {
		got, err := ParseString("{foo:bar10.0}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"foo": String("bar10.0")}})
	})

	t.Run("parse the version strings as unquoted strings", func(t *testing.T) {
		got, err := ParseString("v = 1.2.3-SNAPSHOT\nw = 0.13.7_alpha")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"v": String("1.2.3-SNAPSHOT"), "w": String("0.13.7_alpha")}})
	})

	t.Run("keep parsing the valid numbers as numbers", func(t *testing.T) {
		got, err := ParseString("a = 2.2\nb = 10")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Float64(2.2), "b": Int(10)}})
	})

	t.Run("parse the durations that are adjacent to their units", func(t *testing.T) {
		got, err := ParseString("a = 10s\nb = 5.5s\nc = 2hours")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"a": Duration(10 * time.Second),
			"b": Duration(5500 * time.Millisecond),
			"c": Duration(2 * time.Hour),
		}})
	})

	for input, want := range map[string]Value{
		"106751 days":            Duration(106751 * 24 * time.Hour),
		"106752 days":            String("106752 days"),
		"-365000d":               String("-365000d"),
		"300000.5 days":          String("300000.5 days"),
		"-1e20s":                 String("-1e20s"),
		"9223372036854775807ns":  Duration(1<<63 - 1),
		"-9223372036854775808ns": Duration(-1 << 63),
		"9223372036854775808ns":  String("9223372036854775808ns"),
	} {
		t.Run("parse a duration as a string if it is too long: "+input, func(t *testing.T) {
			got, err := ParseString("a = " + input + "\nb = [" + input + "]\nc = ${a}\nd = every ${a}")
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{Object{"a": want, "b": Array{want}, "c": want, "d": String("every " + input)}})
		})
	}

	for _, tc := range []struct {
		name, input string
		want        Object
	}{
		{"integer", "hours = 5 \nminutes = 30", Object{"hours": Int(5), "minutes": Int(30)}},
		{"Windows line ending", "hours = 5\r\nminutes = 30\r\n", Object{"hours": Int(5), "minutes": Int(30)}},
		{"negative float", "a = -1.5\t\nd { s = 1 \n}", Object{"a": Float64(-1.5), "d": Object{"s": Int(1)}}},
		{"array", "a = [7 \nd, 5 s \nh]", Object{"a": Array{Int(7), String("d"), Duration(5 * time.Second), String("h")}}},
		{"concatenation", "a = x 7 \ns = 1", Object{"a": String("x 7"), "s": Int(1)}},
	} {
		t.Run("do not read the next line as the unit of a number: "+tc.name, func(t *testing.T) {
			got, err := ParseString(tc.input)
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{tc.want})
		})
	}

	t.Run("parse the float durations with space separated units without truncating", func(t *testing.T) {
		got, err := ParseString("a = 0.5 second")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Duration(500 * time.Millisecond)}})
	})

	t.Run("concatenate the float values with the unquoted strings", func(t *testing.T) {
		got, err := ParseString("a = 1.5 foo")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("1.5 foo")}})
	})

	t.Run("render the float values in the shortest exact form", func(t *testing.T) {
		got, err := ParseString("pi = 3.14")
		assertNoError(t, err)
		assertEquals(t, got.GetString("pi"), "3.14")
		assertEquals(t, got.String(), "{pi:3.14}")
	})

	t.Run("parse the unquoted values that contain dots and slashes", func(t *testing.T) {
		got, err := ParseString("host = example.com\nfile = /etc/app.conf")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"host": String("example.com"), "file": String("/etc/app.conf")}})
	})

	t.Run("return a leadingPeriodError if an alphabetic key starts with a period", func(t *testing.T) {
		got, err := ParseString("{.a:1}")
		assertError(t, err, leadingPeriodError(1, 2))
		assertNil(t, got)
	})

	t.Run("return a leadingPeriodError if a numeric key starts with a period", func(t *testing.T) {
		got, err := ParseString(".5 = 1")
		assertError(t, err, leadingPeriodError(1, 1))
		assertNil(t, got)
	})
}

func TestUnquotedStringsWithApostrophesAndParentheses(t *testing.T) {
	for input, want := range map[string]Object{
		"a = don't\r\nb = 2":               {"a": String("don't"), "b": Int(2)},
		"a = don't # it's\nb = 2":          {"a": String("don't"), "b": Int(2)},
		"a = [don't, can't\n'x', 5's]":     {"a": Array{String("don't"), String("can't"), String("'x'"), String("5's")}},
		"o { a = don't }":                  {"o": Object{"a": String("don't")}},
		"a += don't\na += 'x  y'":          {"a": Array{String("don't"), String("'x  y'")}},
		"n = 1\na = '${n}' it's":           {"n": Int(1), "a": String("'1' it's")},
		"a = 1.10 (beta)\nb = 5 s(x)":      {"a": String("1.10 (beta)"), "b": String("5 s(x)")},
		"a = [(5), foo(bar)\nfile(\"x\")]": {"a": Array{String("(5)"), String("foo(bar)"), String("file(x)")}},
		"n = 1\na = (${n})":                {"n": Int(1), "a": String("(1)")},
	} {
		t.Run(input, func(t *testing.T) {
			got, err := ParseString(input)
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{want})
		})
	}
}

func TestConcatenatedKeys(t *testing.T) {
	for input, want := range map[string]Object{
		"don't = 1\n'a b' = 2":        {"don't": Int(1), "'a b'": Int(2)},
		"a/b = 1, 50% { ~c += 2 }":    {"a/b": Int(1), "50%": Object{"~c": Array{Int(2)}}},
		"a  b.c\td = 1":               {"a  b": Object{"c\td": Int(1)}},
		"a.1.5 = 1\nb 5.5 = 2":        {"a": Object{"1": Object{"5": Int(1)}}, "b 5": Object{"5": Int(2)}},
		"a \"b.c\"d = 1":              {"a b.cd": Int(1)},
		"\"\"\"a \"b\n\"\"\" c.d = 1": {"a \"b\n c": Object{"d": Int(1)}},
		"(a) { 'b (c)' = 1 }":         {"(a)": Object{"'b (c)'": Int(1)}},
		"@a = 1":                      {"@a": Int(1)},
		"$a = 1, ^a = 2, ?a = 3":      {"$a": Int(1), "^a": Int(2), "?a": Int(3)},
		"!a = 1, *a = 2, &a.\\a = 3":  {"!a": Int(1), "*a": Int(2), "&a": Object{"\\a": Int(3)}},
		"a.include = 1":               {"a": Object{"include": Int(1)}},
	} {
		t.Run(input, func(t *testing.T) {
			got, err := ParseString(input)
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{want})
		})
	}

	for input, want := range map[string]error{
		"a//b = 1":    invalidKeyValueSeparatorError("a", "", 1, 9),
		"a b\nc = 1":  invalidKeyValueSeparatorError("a b", "c", 2, 1),
		"a \"\\q\"=1": invalidQuotedStringError(`"\q"`, 1, 3),

		"a { b = 1 }}c = 2": invalidKeyError("}", 1, 12),
		"a = [1],]b = 2":    invalidKeyError("]", 1, 9),
		"a = 1\n{b = 2":     invalidKeyError("{", 2, 1),
		"a = 1\n[b = 2":     invalidKeyError("[", 2, 1),
		"a { ,b = 1 }":      invalidKeyError(",", 1, 5),
		"a { :b = 1 }":      invalidKeyError(":", 1, 5),
		"=b = 1":            invalidKeyError("=", 1, 1),
		"a.+b = 1":          invalidKeyError("+", 1, 3),
	} {
		t.Run("return an error: "+input, func(t *testing.T) {
			got, err := ParseString(input)
			assertError(t, err, want)
			assertNil(t, got)
		})
	}

	for path, key := range map[string]string{
		"a  b":      `"a  b"`,
		" a b ":     `"a b"`,
		"a \"b.c\"": `"a b.c"`,
		"x . a b.c": `x."a b".c`,
		"don't (b)": `"don't (b)"`,
	} {
		t.Run("resolve the path: "+path, func(t *testing.T) {
			got, err := ParseString("v = ${" + path + "}\n" + key + " = 1")
			assertNoError(t, err)
			assertEquals(t, got.Get("v"), Int(1))
		})
	}

	t.Run("do not drop the whitespaces inside the key of a path", func(t *testing.T) {
		got, err := ParseString("ab = 1\nc = ${?a b}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"ab": Int(1)}})
	})
}

func TestWhitespaces(t *testing.T) {
	for _, whitespace := range []string{
		"\u00A0", "\u2007", "\u202F", "\uFEFF", "\u1680", "\u2003", "\u3000", // the space separators and the byte order mark
		"\u2028", "\u2029", "\v", "\f", "\x1C", "\x1D", "\x1E", "\x1F", " \u00A0\t",
	} {
		for input, want := range map[string]Object{
			"_a_=_1_":               {"a": Int(1)},
			"a = 1_# comment":       {"a": Int(1)},
			"_\na {\n_b = 1\n_\n}_": {"a": Object{"b": Int(1)}},
			"a = [_1_,_true_]":      {"a": Array{Int(1), Boolean(true)}},
			"a = [_]\nb_{_}":        {"a": Array(nil), "b": Object{}},
			"a_+=_\"x\"_":           {"a": Array{String("x")}},
			"a = 1\nb =_${_a_}_":    {"a": Int(1), "b": Int(1)},
			"a = 1_s":               {"a": Duration(time.Second)},

			"a =_x_y_":                               {"a": String("x_y")},
			"a_b = \"\"\"_x_\"\"\"":                  {"a_b": String("_x_")},
			"a = [1]_[2]_${b}\nb = [3]":              {"a": Array{Int(1), Int(2), Int(3)}, "b": Array{Int(3)}},
			"a = {x = 1}_${b}\nb = {y = 2}":          {"a": Object{"x": Int(1), "y": Int(2)}, "b": Object{"y": Int(2)}},
			"a = [1]\nb = [2]\nc = ${a}_${b}_[3, 4]": {"a": Array{Int(1)}, "b": Array{Int(2)}, "c": Array{Int(1), Int(2), Int(3), Int(4)}},
		} {
			input = strings.ReplaceAll(input, "_", whitespace)

			t.Run(fmt.Sprintf("%+q", input), func(t *testing.T) {
				got, err := ParseString(input)
				assertNoError(t, err)

				expected := Object{}
				for key, value := range want {
					if text, ok := value.(String); ok {
						value = String(strings.ReplaceAll(string(text), "_", whitespace))
					}
					expected[strings.ReplaceAll(key, "_", whitespace)] = value
				}

				assertDeepEqual(t, got, &Config{expected})
			})
		}
	}
}

func TestQuotedStringEscapes(t *testing.T) {
	t.Run("decode the escape sequences in quoted string values", func(t *testing.T) {
		got, err := ParseString(`a = "one\ntwo\tthree\\four\/fiveé"`)
		assertNoError(t, err)
		assertEquals(t, got.GetString("a"), "one\ntwo\tthree\\four/fiveé")
	})

	t.Run("keep the escaped quotes in quoted string values, including at the end", func(t *testing.T) {
		got, err := ParseString(`a = "say \"hi\""`)
		assertNoError(t, err)
		assertEquals(t, got.GetString("a"), `say "hi"`)
	})

	t.Run("decode the escape sequences in quoted keys", func(t *testing.T) {
		got, err := ParseString(`"k\"e\ty" = 1`)
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"k\"e\ty": Int(1)}})
	})

	t.Run("decode the escape sequences in concatenated quoted strings", func(t *testing.T) {
		got, err := ParseString(`a = "x\n" "\"y\""`)
		assertNoError(t, err)
		assertEquals(t, got.GetString("a"), "x\n \"y\"")
	})

	t.Run("return an invalidQuotedStringError if a quoted string value contains an invalid escape sequence", func(t *testing.T) {
		got, err := ParseString(`a = "\q"`)
		assertError(t, err, invalidQuotedStringError(`"\q"`, 1, 5))
		assertNil(t, got)
	})

	t.Run("return an invalidQuotedStringError if a quoted key contains an invalid escape sequence", func(t *testing.T) {
		got, err := ParseString(`"\x41" = 1`)
		assertError(t, err, invalidQuotedStringError(`"\x41"`, 1, 1))
		assertNil(t, got)
	})
}

func TestConcatenations(t *testing.T) {
	t.Run("concatenate an array substitution with an array", func(t *testing.T) {
		got, err := ParseString("b : [ 1, 2 ]\na : ${b} [ 3, 4 ]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"b": Array{Int(1), Int(2)},
			"a": Array{Int(1), Int(2), Int(3), Int(4)},
		}})
	})

	t.Run("concatenate the arrays on the same line", func(t *testing.T) {
		got, err := ParseString("a : [1, 2] [3, 4]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Int(1), Int(2), Int(3), Int(4)}}})
	})

	t.Run("merge the objects concatenated on the same line", func(t *testing.T) {
		got, err := ParseString("a : {x : 1} {y : 2}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"x": Int(1), "y": Int(2)}}})
	})

	t.Run("override the values of the earlier objects if the concatenated objects contain the same key", func(t *testing.T) {
		got, err := ParseString("a : {x : 1} {x : 2}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"x": Int(2)}}})
	})

	t.Run("concatenate an object substitution with an object", func(t *testing.T) {
		got, err := ParseString("base : { x : 1 }\na : ${base} {y : 2}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"base": Object{"x": Int(1)},
			"a":    Object{"x": Int(1), "y": Int(2)},
		}})
	})

	t.Run("not modify the referenced object when it is extended in a concatenation", func(t *testing.T) {
		got, err := ParseString("base : { props : { a : 1 } }\nderived : ${base} { props : { b : 2 } }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"base":    Object{"props": Object{"a": Int(1)}},
			"derived": Object{"props": Object{"a": Int(1), "b": Int(2)}},
		}})
	})

	t.Run("not modify the referenced object when it is extended by multiple concatenations", func(t *testing.T) {
		got, err := ParseString("base : { props : { a : 1 } }\nfirst : ${base} { props : { b : 2 } }\nsecond : ${base} { props : { c : 3 } }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"base":   Object{"props": Object{"a": Int(1)}},
			"first":  Object{"props": Object{"a": Int(1), "b": Int(2)}},
			"second": Object{"props": Object{"a": Int(1), "c": Int(3)}},
		}})
	})

	t.Run("keep the referenced object unchanged if its nested objects are merged with the concatenated object", func(t *testing.T) {
		got, err := ParseString("defaults { db { host = localhost, port = 5432 } }\n" +
			"prod = ${defaults} { db { host = prod } }\n" +
			"staging = ${defaults} { db { port = 6543 } }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"defaults": Object{"db": Object{"host": String("localhost"), "port": Int(5432)}},
			"prod":     Object{"db": Object{"host": String("prod"), "port": Int(5432)}},
			"staging":  Object{"db": Object{"host": String("localhost"), "port": Int(6543)}},
		}})
	})

	t.Run("keep the referenced object unchanged if it is merged in the middle of a concatenation", func(t *testing.T) {
		got, err := ParseString("z = { n = { q = 2 } }\nx = { a = 1 } ${z} { n = { p = 1 } }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"z": Object{"n": Object{"q": Int(2)}},
			"x": Object{"a": Int(1), "n": Object{"q": Int(2), "p": Int(1)}},
		}})
	})

	t.Run("keep a referenced object concatenation unchanged if it is extended with another object", func(t *testing.T) {
		got, err := ParseString("base = { db { host = localhost } }\n" +
			"a = ${base} { db { host = a } }\n" +
			"b = ${a} { db { port = 1 } }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"base": Object{"db": Object{"host": String("localhost")}},
			"a":    Object{"db": Object{"host": String("a")}},
			"b":    Object{"db": Object{"host": String("a"), "port": Int(1)}},
		}})
	})

	t.Run("merge an object with a nested reference to the same object", func(t *testing.T) {
		got, err := ParseString("b = { f = { h = 1 } }\nx = ${b} { f = ${b} }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"b": Object{"f": Object{"h": Int(1)}},
			"x": Object{"f": Object{"h": Int(1), "f": Object{"h": Int(1)}}},
		}})
	})

	t.Run("merge a later object into an earlier object concatenation", func(t *testing.T) {
		got, err := ParseString("a = { b = 1 } { c = 2 }\na = { d = 3 }")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Object{"b": Int(1), "c": Int(2), "d": Int(3)}}})
	})

	t.Run("concatenate a duration as a string with its text", func(t *testing.T) {
		got, err := ParseString("b = 1\na = 1m x\nc = x 1.5 hours\nd = [10s ${b}]\ne = ${?nonExisting}2d\nf = 10s")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"b": Int(1),
			"a": String("1m x"),
			"c": String("x 1.5 hours"),
			"d": Array{String("10s 1")},
			"e": String("2d"),
			"f": Duration(10 * time.Second),
		}})
	})

	for _, tc := range []struct {
		name, input string
		want        Value
	}{
		{"integer", "007 x", String("007 x")},
		{"float", "1.10 beta", String("1.10 beta")},
		{"negative float", "-1.10 x", String("-1.10 x")},
		{"boolean", "on call", String("on call")},
		{"duration without a whitespace", "1.50h x", String("1.50h x")},
		{"last part", "release 1.10", String("release 1.10")},
		{"more than one", "0.10 0.20 no", String("0.10 0.20 no")},
		{"in an array", "[1.10 beta, no entry]", Array{String("1.10 beta"), String("no entry")}},
		{"undefined substitution after a whitespace", "1.0 ${?nonExisting}", String("1.0 ")},
		{"number with only undefined substitutions", "1.10${?nonExisting}", Float64(1.1)},
		{"boolean with only undefined substitutions", "yes${?nonExisting}", Boolean(true)},
	} {
		t.Run("concatenate a number or boolean with its text: "+tc.name, func(t *testing.T) {
			got, err := ParseString("a = " + tc.input)
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{Object{"a": tc.want}})
		})
	}

	t.Run("concatenate a number or boolean that comes through a substitution with its text", func(t *testing.T) {
		got, err := ParseString("a = 2.10\nb = on\nc = ${a}.4\nd = ${b} call\ne = ${a}\nf = ${?nonExisting}${a}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"a": Float64(2.1), "b": Boolean(true), "c": String("2.10.4"), "d": String("on call"), "e": Float64(2.1), "f": Float64(2.1),
		}})
	})

	t.Run("concatenate a duration that comes through a substitution with its text", func(t *testing.T) {
		got, err := ParseString("a = 60s\nb = 30 minute\nc = sleep ${a}\nd = ${b}s\ne = ${a}\nf = ${?nonExisting}${a}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"a": Duration(time.Minute), "b": Duration(30 * time.Minute), "c": String("sleep 60s"), "d": String("30 minutes"),
			"e": Duration(time.Minute), "f": Duration(time.Minute),
		}})
		assertEquals(t, got.GetDuration("d"), 30*time.Minute)
	})

	t.Run("concatenate the values in a root array", func(t *testing.T) {
		got, err := ParseString("[${?nonExisting}, 1.10 x, {a = 1.10}]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Array{String("1.10 x"), Object{"a": Float64(1.1)}}})
	})

	t.Run("get a number, a boolean and a duration of an unresolved config", func(t *testing.T) {
		config, err := ParseStringUnresolved("a = 1.10\nb = on\nc = 60s")
		assertNoError(t, err)
		assertDeepEqual(t, config.Get("a"), Float64(1.1))
		assertDeepEqual(t, config.Get("b"), Boolean(true))
		assertDeepEqual(t, config.Get("c"), Duration(time.Minute))
	})

	t.Run("concatenate the arrays with a substitution in the middle", func(t *testing.T) {
		got, err := ParseString("x : [2, 3]\na : [1] ${x} [4]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"x": Array{Int(2), Int(3)},
			"a": Array{Int(1), Int(2), Int(3), Int(4)},
		}})
	})

	t.Run("concatenate two array substitutions", func(t *testing.T) {
		got, err := ParseString("x : [1]\ny : [2]\na : ${x} ${y}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"x": Array{Int(1)},
			"y": Array{Int(2)},
			"a": Array{Int(1), Int(2)},
		}})
	})

	t.Run("concatenate the arrays inside an array", func(t *testing.T) {
		got, err := ParseString("a : [ [1] [2], 3 ]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Array{Int(1), Int(2)}, Int(3)}}})
	})

	t.Run("merge the concatenated objects inside an array", func(t *testing.T) {
		got, err := ParseString("a : [ {x : 1} {y : 2} ]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Object{"x": Int(1), "y": Int(2)}}}})
	})

	t.Run("return a missingCommaError if an array is followed by a simple value", func(t *testing.T) {
		got, err := ParseString("a : [1] foo")
		assertError(t, err, missingCommaError(1, 9))
		assertNil(t, got)
	})

	t.Run("return a missingCommaError if a simple value is followed by an object", func(t *testing.T) {
		got, err := ParseString("a : foo {x : 1}")
		assertError(t, err, missingCommaError(1, 9))
		assertNil(t, got)
	})

	t.Run("return an error if a substitution resolving to a string is concatenated with an array", func(t *testing.T) {
		got, err := ParseString("s : foo\na : ${s} [1]")
		assertError(t, err, invalidConcatenationError())
		assertNil(t, got)
	})

	t.Run("return an error if a substitution resolving to an object is concatenated with an array", func(t *testing.T) {
		got, err := ParseString("o : { x : 1 }\na : ${o} [1]")
		assertError(t, err, invalidConcatenationError())
		assertNil(t, got)
	})

	for _, tc := range []struct {
		name, input string
		want        Object
	}{
		{"arrays", "a = [\n1\n] [2]\nb = 3", Object{"a": Array{Int(1), Int(2)}, "b": Int(3)}},
		{"objects", "a = {\nk = 1\n} {\nm = 2\n} {n = 3}\nb = 3", Object{"a": Object{"k": Int(1), "m": Int(2), "n": Int(3)}, "b": Int(3)}},
		{"object of a dotted key", "x.a = {\nk = 1\n} {m = 2}", Object{"x": Object{"a": Object{"k": Int(1), "m": Int(2)}}}},
		{"array and substitution", "a = [\n1\n] ${b}\nb = [2]", Object{"a": Array{Int(1), Int(2)}, "b": Array{Int(2)}}},
		{"array and self-reference", "a = [1]\na = [\n2\n] ${a}", Object{"a": Array{Int(2), Int(1)}}},
		{"appended array", "a += [\n1\n] [2]", Object{"a": Array{Array{Int(1), Int(2)}}}},
		{"multi-line string", "a = \"\"\"x\ny\"\"\" z\nb = 3", Object{"a": String("x\ny z"), "b": Int(3)}},
	} {
		t.Run("concatenate the values that follow a value of several lines: "+tc.name, func(t *testing.T) {
			got, err := ParseString(tc.input)
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{tc.want})
		})
	}

	t.Run("do not concatenate the next line to an unquoted string with an apostrophe", func(t *testing.T) {
		got, err := ParseString("a = don't\nb = 2")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("don't"), "b": Int(2)}})
	})

	t.Run("keep the arrays on separate lines as separate values", func(t *testing.T) {
		got, err := ParseString("a : [1, 2]\nb : [3, 4]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Int(1), Int(2)}, "b": Array{Int(3), Int(4)}}})
	})
}

func TestPlusEquals(t *testing.T) {
	t.Run("create an array with the value if the key has no earlier value", func(t *testing.T) {
		got, err := ParseString("a += 42")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Int(42)}}})
	})

	t.Run("append the value to the earlier array of the key", func(t *testing.T) {
		got, err := ParseString("a: [5], a += 42\nb += 1\nb += 2")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Int(5), Int(42)}, "b": Array{Int(1), Int(2)}}})
	})

	t.Run("append the value to the earlier value of the key in another object block or path expression", func(t *testing.T) {
		got, err := ParseString("x { a = [0] }\nx { a += 1 }\nx.a += 2")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"x": Object{"a": Array{Int(0), Int(1), Int(2)}}}})
	})

	t.Run("append the value to an earlier value of the key that resolves to an array", func(t *testing.T) {
		got, err := ParseString("a = ${x}\na += 2\nx = [1]\nb = ${?nonExisting}\nb += 1\nc = [1] [2]\nc += 3")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"a": Array{Int(1), Int(2)},
			"x": Array{Int(1)},
			"b": Array{Int(1)},
			"c": Array{Int(1), Int(2), Int(3)},
		}})
	})

	t.Run("append a concatenated value", func(t *testing.T) {
		got, err := ParseString("a = [1]\na += 2 3")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Int(1), String("2 3")}}})
	})

	t.Run("append the value to the earlier array of the key in the including file", func(t *testing.T) {
		got, err := ParseResource("testdata/plus-equals.conf")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"p": Array{String("a"), String("b")}}})
	})

	t.Run("return an error if the earlier value of the key is not an array", func(t *testing.T) {
		got, err := ParseString("a: 1, a += 42")
		assertError(t, err, invalidConcatenationError())
		assertNil(t, got)
	})

	t.Run("return the error of the value", func(t *testing.T) {
		got, err := ParseString("a += [42")
		assertError(t, err, invalidArrayError("parenthesis do not match", 1, 7))
		assertNil(t, got)
	})
}

func TestSubstitutionsOfFilesIncludedInObjects(t *testing.T) {
	t.Run("resolve the substitutions of the included file in the object it is included in, then from the root", func(t *testing.T) {
		got, err := ParseResource("testdata/include-in-object.conf")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{
			"z": Int(5),
			"a": Object{
				"x": Int(42),
				"y": Int(42),
				"w": Int(5),
				"b": String("1 2"),
				"l": Array{Int(0), Int(1)},
				"n": Object{"u": Int(1), "v": Int(1)},
			},
		}})
	})

	t.Run("find a path through the substitutions of the included file", func(t *testing.T) {
		included := t.TempDir() + "/included.conf"
		assertNoError(t, os.WriteFile(included, []byte("s = ${x}\nu = ${?nonExisting}"), 0o600))

		got, err := ParseString(fmt.Sprintf("a = [${o.s.c}, ${?o.u.c}]\no { include \"%s\" }\nx { c = 1 }", included))
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{Int(1)}, "o": Object{"s": Object{"c": Int(1)}}, "x": Object{"c": Int(1)}}})
	})

	t.Run("quote a key with special characters in the path of a substitution of the included file", func(t *testing.T) {
		included := t.TempDir() + "/included.conf"
		assertNoError(t, os.WriteFile(included, []byte(`z = ${"x:y"}`), 0o600))

		config, err := ParseStringUnresolved(fmt.Sprintf("a { include \"%s\" }", included))
		assertNoError(t, err)
		assertEquals(t, config.String(), `{a:{z:${a."x:y"}}}`)

		_, err = config.Resolve()
		assertError(t, err, errors.New(`could not resolve substitution: ${"x:y"} to a value`))
	})

	t.Run("return an error if a substitution of the included file refers to its own field, which is in the object", func(t *testing.T) {
		got, err := ParseString("z = 5\na { include \"testdata/include-in-object-cycle.conf\" }")
		assertError(t, err, errors.New("detected substitution cycle: ${a.z}"))
		assertNil(t, got)
	})
}

func TestValidateIncludeValue(t *testing.T) {
	t.Run("return error if the include value starts with 'file' but opening parenthesis is missing", func(t *testing.T) {
		parser := newParser(strings.NewReader("include file[abc.conf]"))
		advanceScanner(t, parser, "file")
		expectedError := invalidValueError("missing opening parenthesis", 1, 13)
		got, err := parser.validateIncludeValue()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return error if the include value starts with 'file' but closing parenthesis is missing", func(t *testing.T) {
		parser := newParser(strings.NewReader("include file(abc.conf"))
		advanceScanner(t, parser, "file")
		expectedError := invalidValueError("missing closing parenthesis", 1, 17)
		got, err := parser.validateIncludeValue()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return error if the include value starts with 'classpath' but opening parenthesis is missing", func(t *testing.T) {
		parser := newParser(strings.NewReader("include classpath[abc.conf]"))
		advanceScanner(t, parser, "classpath")
		expectedError := invalidValueError("missing opening parenthesis", 1, 18)
		got, err := parser.validateIncludeValue()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return error if the include value starts with 'classpath' but closing parenthesis is missing", func(t *testing.T) {
		parser := newParser(strings.NewReader("include classpath(abc.conf"))
		advanceScanner(t, parser, "classpath")
		expectedError := invalidValueError("missing closing parenthesis", 1, 22)
		got, err := parser.validateIncludeValue()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return error if the include value does not start with double quotes", func(t *testing.T) {
		parser := newParser(strings.NewReader("include abc.conf"))
		advanceScanner(t, parser, "abc")
		expectedError := invalidValueError("expected quoted string, optionally wrapped in 'file(...)' or 'classpath(...)'", 1, 9)
		got, err := parser.validateIncludeValue()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return error if the include value does not end with double quotes", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include "abc.conf`))
		advanceScanner(t, parser, `"abc.conf`)
		expectedError := invalidValueError("expected quoted string, optionally wrapped in 'file(...)' or 'classpath(...)'", 1, 9)
		got, err := parser.validateIncludeValue()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return error if the include value is just a double quotes", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include "`))
		advanceScanner(t, parser, `"`)
		expectedError := invalidValueError("expected quoted string, optionally wrapped in 'file(...)' or 'classpath(...)'", 1, 9)
		got, err := parser.validateIncludeValue()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return the path with quotes removed", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include "abc.conf"`))
		advanceScanner(t, parser, `"abc.conf"`)
		expected := &include{path: "abc.conf", required: false}
		got, err := parser.validateIncludeValue()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return the include token containing the path in file(...) with quotes removed and required as 'false'", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include file("abc.conf")`))
		advanceScanner(t, parser, "file")
		got, err := parser.validateIncludeValue()
		expected := &include{path: "abc.conf", required: false}
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return the include token containing the path in classpath(...) with quotes removed and required as 'false'", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include classpath("abc.conf")`))
		advanceScanner(t, parser, "classpath")
		expected := &include{path: "abc.conf", classpath: true, required: false}
		got, err := parser.validateIncludeValue()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return error if the include value starts with 'required' but opening parenthesis is missing", func(t *testing.T) {
		parser := newParser(strings.NewReader("include required[abc.conf]"))
		advanceScanner(t, parser, "required")
		expectedError := invalidValueError("missing opening parenthesis", 1, 17)
		got, err := parser.validateIncludeValue()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return error if the include value starts with 'required' but closing parenthesis is missing", func(t *testing.T) {
		parser := newParser(strings.NewReader("include required(abc.conf"))
		advanceScanner(t, parser, "required")
		expectedError := invalidValueError("missing closing parenthesis", 1, 21)
		got, err := parser.validateIncludeValue()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return the include token containing the path in required(file(...)) with quotes removed, and required as 'true'", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include required(file("abc.conf"))`))
		advanceScanner(t, parser, "required")
		got, err := parser.validateIncludeValue()
		expected := &include{path: "abc.conf", required: true}
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("return the include token containing the path in required(classpath(...)) with quotes removed and required as 'true'", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include required(classpath("abc.conf"))`))
		advanceScanner(t, parser, "required")
		expected := &include{path: "abc.conf", classpath: true, required: true}
		got, err := parser.validateIncludeValue()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})
}

func TestParseIncludedResource(t *testing.T) {
	t.Run("return the error from the validateIncludeValue method if it returns an error", func(t *testing.T) {
		parser := newParser(strings.NewReader("include abc.conf"))
		advanceScanner(t, parser, "abc")
		expectedError := invalidValueError("expected quoted string, optionally wrapped in 'file(...)' or 'classpath(...)'", 1, 9)
		object, err := parser.parseIncludedResource()
		assertError(t, err, expectedError)
		assertNil(t, object)
	})

	t.Run("return an empty object if the file does not exist and the include token is not required", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include "nonExistFile.conf"`))
		advanceScanner(t, parser, `"nonExistFile.conf"`)
		got, err := parser.parseIncludedResource()
		assertNil(t, err)
		assertDeepEqual(t, got, Object{})
	})

	t.Run("return an error if the file does not exist but the include token is required", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include required("nonExistFile.conf")`))
		advanceScanner(t, parser, "required")
		expectedError := fmt.Errorf("could not parse resource: %w", &os.PathError{Op: "open", Path: "nonExistFile.conf", Err: errors.New("no such file or directory")})
		object, err := parser.parseIncludedResource()
		assertError(t, err, expectedError)
		assertNil(t, object)
	})

	t.Run("return an error if the included file contains an array as the value", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include "testdata/array.conf"`))
		advanceScanner(t, parser, `"testdata/array.conf"`)
		expectedError := errors.New("invalid value! at: testdata/array.conf:1:1, included file cannot contain an array as the root value")
		object, err := parser.parseIncludedResource()
		assertError(t, err, expectedError)
		assertNil(t, object)
	})

	t.Run("parse the included resource and return the parsed object if there is no error", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include "testdata/x.conf"`))
		advanceScanner(t, parser, `"testdata/x.conf"`)
		got, err := parser.parseIncludedResource()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"a": Int(1), "x": Int(7), "y": String("foo")})
	})

	t.Run("include the .json and .conf versions of the file if the include path has no extension", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include "testdata/nested/noext"`))
		advanceScanner(t, parser, `"testdata/nested/noext"`)
		got, err := parser.parseIncludedResource()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"from-json": Int(1), "from-conf": Int(2), "priority": String("conf")})
	})

	t.Run("return an empty object if no version of the extensionless file exists and the include token is not required", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include "nonExistBase"`))
		advanceScanner(t, parser, `"nonExistBase"`)
		got, err := parser.parseIncludedResource()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{})
	})

	t.Run("return an error if no version of the extensionless file exists but the include token is required", func(t *testing.T) {
		parser := newParser(strings.NewReader(`include required("nonExistBase")`))
		advanceScanner(t, parser, "required")
		expectedError := fmt.Errorf("could not parse resource: %w", &os.PathError{Op: "open", Path: "nonExistBase", Err: errors.New("no such file or directory")})
		object, err := parser.parseIncludedResource()
		assertError(t, err, expectedError)
		assertNil(t, object)
	})

	t.Run("return an error if the file exists but cannot be opened, even if the include token is not required", func(t *testing.T) {
		link := t.TempDir() + "/link.conf"
		assertNoError(t, os.Symlink(link, link))

		got, err := ParseString(fmt.Sprintf(`include "%s"`, link))
		assertError(t, err, fmt.Errorf("could not parse resource: open %s: too many levels of symbolic links", link))
		assertNil(t, got)
	})

	t.Run("treat a directory as a file that does not exist", func(t *testing.T) {
		dir := t.TempDir()
		assertNoError(t, os.Mkdir(dir+"/app", 0o700))

		got, err := ParseString(fmt.Sprintf(`include "%s/app"`, dir))
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{}})

		got, err = ParseString(fmt.Sprintf(`include required("%s/app")`, dir))
		assertError(t, err, fmt.Errorf("could not parse resource: read %s/app: is a directory", dir))
		assertNil(t, got)

		assertNoError(t, os.WriteFile(dir+"/app.conf", []byte("a = 1"), 0o600))

		got, err = ParseString(fmt.Sprintf(`include required("%s/app")`, dir))
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1)}})
	})

	t.Run("return an error if the files include each other", func(t *testing.T) {
		dir := t.TempDir()

		for file, text := range map[string]string{
			"self.conf":  "a = 1\ninclude \"self.conf\"",
			"main.conf":  `include "one.conf"`,
			"one.conf":   `include required("two.conf")`,
			"two.conf":   `include "three.conf"`,
			"three.conf": "a = 1\n  include \"one\"",
		} {
			assertNoError(t, os.WriteFile(dir+"/"+file, []byte(text), 0o600))
		}

		for file, want := range map[string]string{
			"self.conf": "invalid value! at: 2:9, include cycle: DIR/self.conf -> DIR/self.conf",
			"main.conf": "invalid value! at: DIR/three.conf:2:11, include cycle: DIR/one.conf -> DIR/two.conf -> DIR/three.conf -> DIR/one.conf",
		} {
			got, err := ParseResource(dir + "/" + file)
			assertError(t, err, errors.New(strings.ReplaceAll(want, "DIR", dir)))
			assertNil(t, got)
		}
	})

	t.Run("return an error if a file that the included file requires does not exist", func(t *testing.T) {
		dir := t.TempDir()

		for file, text := range map[string]string{
			"outer.conf": `include "inner.conf"`,
			"inner.conf": "a = 1\ninclude required(\"missing.conf\")",
			"inner.json": `{ "b": 2 }`,
		} {
			assertNoError(t, os.WriteFile(dir+"/"+file, []byte(text), 0o600))
		}

		expectedError := fmt.Errorf("could not parse resource: open %s/missing.conf: no such file or directory", dir)

		for _, file := range []string{"inner.conf", "outer.conf", "inner"} {
			for _, include := range []string{`include "%s/%s"`, `include required("%s/%s")`} {
				got, err := ParseString(fmt.Sprintf(include, dir, file))
				assertError(t, err, expectedError)
				assertNil(t, got)
			}
		}
	})

	t.Run("resolve the classpath includes against the directory of the top-level parsed file", func(t *testing.T) {
		got, err := ParseResource("testdata/cp-root.conf")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"root-value": Int(1), "mid-value": Int(2), "leaf-value": Int(3)}})
	})

	t.Run("use an absolute include path as it is instead of resolving it against the directory of the including file", func(t *testing.T) {
		dir := t.TempDir()
		absPath := dir + "/abs.conf"
		assertNoError(t, os.WriteFile(absPath, []byte("a = 1\ninclude \"sibling.conf\""), 0o600))
		assertNoError(t, os.WriteFile(dir+"/sibling.conf", []byte("b = 2"), 0o600))

		for _, include := range []string{`include "%s"`, `include file("%s")`, `include required(file("%s"))`} {
			got, err := ParseString(fmt.Sprintf(include, absPath))
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{Object{"a": Int(1), "b": Int(2)}})
		}
	})

	t.Run("accept only comments around the root object of the included file", func(t *testing.T) {
		included := t.TempDir() + "/included.conf"

		for input, want := range map[string]string{
			"# comment\n{ a = 1 }\n# comment\n": "",
			"# comment\n{ a = 1 }\nb = 2":       "invalid config object! at: " + included + ":3:1, invalid token b",
			"{ a = 1 }, b = 2":                  "invalid config object! at: " + included + ":1:10, invalid token ,",
			"# comment\n[1]":                    "invalid value! at: " + included + ":2:1, included file cannot contain an array as the root value",
		} {
			assertNoError(t, os.WriteFile(included, []byte(input), 0o600))

			got, err := ParseString(fmt.Sprintf(`include "%s"`, included))
			if want != "" {
				assertError(t, err, errors.New(want))
				assertNil(t, got)

				continue
			}

			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{Object{"a": Int(1)}})
		}
	})

	t.Run("return the path of the included file that has the error", func(t *testing.T) {
		const includeOuter, includeInner = `include "outer.conf"`, `include "inner.conf"`

		dir := t.TempDir()

		for _, test := range []struct{ main, outer, inner, want string }{
			{includeOuter, includeInner, "a = 1\n}", "invalid key! at: " + dir + `/inner.conf:2:1, "}" is a forbidden character in keys`},
			{includeOuter, includeInner + "\n}", "a = 1", "invalid key! at: " + dir + `/outer.conf:2:1, "}" is a forbidden character in keys`},
			{includeOuter + "\n}", includeInner, "a = 1", `invalid key! at: 2:1, "}" is a forbidden character in keys`},
			{includeOuter, includeInner, "[1]", "invalid value! at: " + dir + "/inner.conf:1:1, included file cannot contain an array as the root value"},
		} {
			for file, text := range map[string]string{"main.conf": test.main, "outer.conf": test.outer, "inner.conf": test.inner} {
				assertNoError(t, os.WriteFile(dir+"/"+file, []byte(text), 0o600))
			}

			got, err := ParseResource(dir + "/main.conf")
			assertError(t, err, errors.New(test.want))
			assertNil(t, got)
		}
	})

	t.Run("resolve a classpath include that starts with a slash against the classpath root", func(t *testing.T) {
		got, err := ParseString(`include required(classpath("/testdata/x.conf"))`)
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Int(1), "x": Int(7), "y": String("foo")}})
	})
}

func TestExtractArray(t *testing.T) {
	t.Run("return invalidArray error if the first token is not '['", func(t *testing.T) {
		parser := newParser(strings.NewReader("{a:1}"))
		parser.advance()
		expectedError := invalidArrayError(fmt.Sprintf("%q is not an array start token", "{"), 1, 1)
		got, err := parser.extractArray()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return leadingCommaError if the array starts with a comma", func(t *testing.T) {
		parser := newParser(strings.NewReader("[,1]"))
		parser.advance()
		expectedError := leadingCommaError(1, 2)
		got, err := parser.extractArray()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("extract the empty array", func(t *testing.T) {
		parser := newParser(strings.NewReader("[]"))
		parser.advance()
		got, err := parser.extractArray()
		assertNoError(t, err)
		assertEquals(t, len(got), 0)
	})

	t.Run("extract the empty array if it contains only a comment", func(t *testing.T) {
		parser := newParser(strings.NewReader("[ // comment\n]"))
		parser.advance()
		got, err := parser.extractArray()
		assertNoError(t, err)
		assertEquals(t, len(got), 0)
	})

	t.Run("return leadingCommaError if the array starts with a comma after a comment", func(t *testing.T) {
		parser := newParser(strings.NewReader("[ // comment\n,1]"))
		parser.advance()
		expectedError := leadingCommaError(2, 1)
		got, err := parser.extractArray()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return the error if any error occurs in extractValue method", func(t *testing.T) {
		parser := newParser(strings.NewReader("[&a]"))
		parser.advance()
		expectedError := invalidValueError(fmt.Sprintf("unknown value: %q", "&"), 1, 2)
		got, err := parser.extractArray()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("extract the array successfully if it contains an unquoted string value", func(t *testing.T) {
		parser := newParser(strings.NewReader("[example.com]"))
		parser.advance()
		got, err := parser.extractArray()
		assertNoError(t, err)
		assertDeepEqual(t, got, Array{String("example.com")})
	})

	t.Run("return invalidArrayError if the closing parenthesis is missing", func(t *testing.T) {
		parser := newParser(strings.NewReader("[1"))
		parser.advance()
		expectedError := invalidArrayError("parenthesis do not match", 1, 2)
		got, err := parser.extractArray()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return invalidArrayError if the closing parenthesis is missing after a whitespace", func(t *testing.T) {
		parser := newParser(strings.NewReader("[1 "))
		parser.advance()
		expectedError := invalidArrayError("parenthesis do not match", 1, 4)
		got, err := parser.extractArray()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return invalidArrayError if the closing parenthesis is missing after a concatenation", func(t *testing.T) {
		parser := newParser(strings.NewReader("[a b "))
		parser.advance()
		expectedError := invalidArrayError("parenthesis do not match", 1, 6)
		got, err := parser.extractArray()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return invalidArrayError if the closing parenthesis is missing after a negative number", func(t *testing.T) {
		parser := newParser(strings.NewReader("[-1"))
		parser.advance()
		expectedError := invalidArrayError("parenthesis do not match", 1, 4)
		got, err := parser.extractArray()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return missingCommaError if there is no comma or ASCII newline between the array elements and elements separated with a forbidden character", func(t *testing.T) {
		parser := newParser(strings.NewReader("[1@2]"))
		parser.advance()
		expectedError := missingCommaError(1, 3)
		got, err := parser.extractArray()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("return missingCommaError if a concatenation is followed by a value of another type", func(t *testing.T) {
		got, err := ParseString("a = [x y {b = 1}]")
		assertError(t, err, missingCommaError(1, 10))
		assertNil(t, got)
	})

	t.Run("return adjacentCommasError if there are two adjacent commas between the elements of the array", func(t *testing.T) {
		parser := newParser(strings.NewReader("[1,,2]"))
		parser.advance()
		expectedError := adjacentCommasError(1, 4)
		got, err := parser.extractArray()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})

	t.Run("extract the array without an error even if the array ends with a comma", func(t *testing.T) {
		parser := newParser(strings.NewReader("[1,]"))
		parser.advance()
		got, err := parser.extractArray()
		assertNoError(t, err)
		assertDeepEqual(t, got, Array{Int(1)})
	})

	t.Run("extract the array without an error when the trailing comma is followed by a comment", func(t *testing.T) {
		parser := newParser(strings.NewReader("[1,#comment\n]"))
		parser.advance()
		got, err := parser.extractArray()
		assertNoError(t, err)
		assertDeepEqual(t, got, Array{Int(1)})
	})

	t.Run("extract the array without an error if elements are separated with ASCII newline", func(t *testing.T) {
		parser := newParser(strings.NewReader("[1\n2]"))
		parser.advance()
		got, err := parser.extractArray()
		assertNoError(t, err)
		assertDeepEqual(t, got, Array{Int(1), Int(2)})
	})

	for _, tc := range []struct {
		name, input string
		want        Array
	}{
		{"strings", "[a b\nc d]", Array{String("a b"), String("c d")}},
		{"single value", "[a b\nc]", Array{String("a b"), String("c")}},
		{"whitespaces at the end of the line", "[a b \t\r\n\n c d]", Array{String("a b"), String("c d")}},
		{"number-like texts", "[1_000 ms\n2_000 ms]", Array{String("1_000 ms"), String("2_000 ms")}},
		{"substitutions", "[${?nonExisting}a\n${?nonExisting}b]", Array{String("a"), String("b")}},
		{"arrays", "[[1] [2]\n[3] [4]]", Array{Array{Int(1), Int(2)}, Array{Int(3), Int(4)}}},
		{"object that ends on the next line", "[{a = 1} {b = 2\n} {c = 3}\n{d = 4}]", Array{Object{"a": Int(1), "b": Int(2), "c": Int(3)}, Object{"d": Int(4)}}},
		{"array of several lines", "[[\n1\n] [2]\n[3]]", Array{Array{Int(1), Int(2)}, Array{Int(3)}}},
		{"object of several lines", "[{\na = 1\n} {} {b = 2}\n{a = 3}]", Array{Object{"a": Int(1), "b": Int(2)}, Object{"a": Int(3)}}},
		{"multi-line string", "[\"\"\"x\ny\"\"\" z\n\"\"\"x\ny\"\"\"]", Array{String("x\ny z"), String("x\ny")}},
		{"comment with an apostrophe", "[1 # don't\n2]", Array{Int(1), Int(2)}},
	} {
		t.Run("extract the concatenated elements on separate lines: "+tc.name, func(t *testing.T) {
			got, err := ParseString("a = " + tc.input)
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{Object{"a": tc.want}})
		})
	}

	t.Run("extract the array without an error if a line ends with a comment starting with the '#' character", func(t *testing.T) {
		parser := newParser(strings.NewReader(`
		[
			1,
			2 # this is a comment
		]
        `))
		parser.advance()
		got, err := parser.extractArray()
		assertNoError(t, err)
		assertDeepEqual(t, got, Array{Int(1), Int(2)})
	})

	t.Run("extract the array", func(t *testing.T) {
		parser := newParser(strings.NewReader("[1, 2]"))
		parser.advance()
		expected := Array{Int(1), Int(2)}
		got, err := parser.extractArray()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})
}

func TestExtractValue(t *testing.T) {
	t.Run("skip the comment at the beginning of the value", func(t *testing.T) {
		config := `
			a: # this is a comment
			1`
		parser := newParser(strings.NewReader(config))
		advanceScanner(t, parser, "#")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertEquals(t, got, Int(1))
	})

	t.Run("extract int duration", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:1 second"))
		advanceScanner(t, parser, "1")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertEquals(t, got, Duration(time.Second))
	})

	t.Run("extract int value", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:1"))
		advanceScanner(t, parser, "1")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertEquals(t, got, Int(1))
	})

	t.Run("extract float duration value", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:1.5 seconds"))
		advanceScanner(t, parser, "1.5")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertEquals(t, got, Duration(1500*time.Millisecond))
	})

	t.Run("extract float value", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:1.5"))
		advanceScanner(t, parser, "1.5")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertEquals(t, got, Float64(1.5))
	})

	t.Run("extract the value that starts with number and contains an 'e' (which causes Scanner library to recognize it as float)", func(t *testing.T) {
		parser := newParser(strings.NewReader("uuid = 123e4567-e89b-12d3-a456-426614174000"))
		advanceScanner(t, parser, "123e4567")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertEquals(t, got, String("123e4567-e89b-12d3-a456-426614174000"))
	})

	t.Run("extract multi-line string", func(t *testing.T) {
		config := `a: """
			this is a
			multi-line string
		"""`
		parser := newParser(strings.NewReader(config))
		advanceScanner(t, parser, `""`)
		expected := String(`
			this is a
			multi-line string
		`)
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertEquals(t, got, expected)
	})

	t.Run("extract string value", func(t *testing.T) {
		parser := newParser(strings.NewReader(`a:"b"`))
		advanceScanner(t, parser, `"b"`)
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertEquals(t, got, String("b"))
	})

	t.Run("extract null value", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:null"))
		advanceScanner(t, parser, "null")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertEquals(t, got, null)
	})

	var booleanTestCases = []struct {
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

	for _, tc := range booleanTestCases {
		t.Run(fmt.Sprintf("extract boolean value: %q", tc.input), func(t *testing.T) {
			parser := newParser(strings.NewReader(fmt.Sprintf("a:%s", tc.input)))
			advanceScanner(t, parser, tc.input)
			got, err := parser.extractValue()
			assertNoError(t, err)
			assertEquals(t, got, tc.expected)
		})
	}

	t.Run("extract unquoted string value", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:bbb"))
		advanceScanner(t, parser, "bbb")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertEquals(t, got, String("bbb"))
	})

	t.Run("extract object value", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:{b:1}"))
		advanceScanner(t, parser, "{")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertDeepEqual(t, got, Object{"b": Int(1)})
	})

	t.Run("extract array value", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:[1]"))
		advanceScanner(t, parser, "[")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertDeepEqual(t, got, Array{Int(1)})
	})

	t.Run("extract substitution value", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${b}"))
		advanceScanner(t, parser, "$")
		expected := &Substitution{path: "b", optional: false}
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertDeepEqual(t, got, expected)
	})

	t.Run("extract unquoted string value if the value is non-alphanumeric and non-forbidden character", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:bbb.ccc"))
		advanceScanner(t, parser, ".")
		got, err := parser.extractValue()
		assertNoError(t, err)
		assertDeepEqual(t, got, String("."))
	})

	t.Run("return error for an unknown value", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:&"))
		advanceScanner(t, parser, "&")
		expectedError := invalidValueError(fmt.Sprintf("unknown value: %q", "&"), 1, 3)
		got, err := parser.extractValue()
		assertError(t, err, expectedError)
		assertNil(t, got)
	})
}

func TestExtractDurationUnit(t *testing.T) {
	var durationTestCases = []struct {
		input    string
		expected time.Duration
	}{
		{"ns", time.Nanosecond},
		{"nano", time.Nanosecond},
		{"nanos", time.Nanosecond},
		{"nanosecond", time.Nanosecond},
		{"nanoseconds", time.Nanosecond},
		{"us", time.Microsecond},
		{"micro", time.Microsecond},
		{"micros", time.Microsecond},
		{"microsecond", time.Microsecond},
		{"microseconds", time.Microsecond},
		{"ms", time.Millisecond},
		{"milli", time.Millisecond},
		{"millis", time.Millisecond},
		{"millisecond", time.Millisecond},
		{"milliseconds", time.Millisecond},
		{"s", time.Second},
		{"second", time.Second},
		{"seconds", time.Second},
		{"m", time.Minute},
		{"minute", time.Minute},
		{"minutes", time.Minute},
		{"h", time.Hour},
		{"hour", time.Hour},
		{"hours", time.Hour},
		{"d", time.Hour * 24},
		{"day", time.Hour * 24},
		{"days", time.Hour * 24},
		{"nonDurationUnit", time.Duration(0)},
	}

	for _, tc := range durationTestCases {
		t.Run(fmt.Sprintf("extract duration unit: %s", tc.input), func(t *testing.T) {
			parser := newParser(strings.NewReader(fmt.Sprintf("a:1 %s", tc.input)))
			advanceScanner(t, parser, "1")
			got := parser.extractDurationUnit()
			assertEquals(t, got, tc.expected)
		})
	}
}

func TestExtractSubstitution(t *testing.T) {
	t.Run("return invalidSubstitutionError if the path expression is empty", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${}"))
		advanceScanner(t, parser, "$")
		expectedError := invalidSubstitutionError("path expression cannot be empty", 1, 5)
		substitution, err := parser.extractSubstitution()
		assertError(t, err, expectedError)
		assertNil(t, substitution)
	})

	t.Run("return leadingPeriodError if the path expression starts with a period '.' ", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${.a}"))
		advanceScanner(t, parser, "$")
		expectedError := leadingPeriodError(1, 5)
		substitution, err := parser.extractSubstitution()
		assertError(t, err, expectedError)
		assertNil(t, substitution)
	})

	t.Run("...", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${#comment}"))
		advanceScanner(t, parser, "$")
		expectedError := invalidSubstitutionError("comments are not allowed inside substitutions", 1, 5)
		substitution, err := parser.extractSubstitution()
		assertError(t, err, expectedError)
		assertNil(t, substitution)
	})

	t.Run("return adjacentPeriodsError if the substitution path contains two adjacent periods", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${b..c}"))
		advanceScanner(t, parser, "$")
		expectedError := adjacentPeriodsError(1, 7)
		substitution, err := parser.extractSubstitution()
		assertError(t, err, expectedError)
		assertNil(t, substitution)
	})

	t.Run("return invalidSubstitutionError if the closing parenthesis is missing", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${b"))
		advanceScanner(t, parser, "$")
		expectedError := invalidSubstitutionError("missing closing parenthesis", 1, 5)
		substitution, err := parser.extractSubstitution()
		assertError(t, err, expectedError)
		assertNil(t, substitution)
	})

	t.Run("return invalidSubstitutionError if the closing parenthesis is missing after a path separator", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${b."))
		advanceScanner(t, parser, "$")
		expectedError := invalidSubstitutionError("missing closing parenthesis", 1, 6)
		substitution, err := parser.extractSubstitution()
		assertError(t, err, expectedError)
		assertNil(t, substitution)
	})

	t.Run("return invalidSubstitutionError if the closing parenthesis is missing in a multi segment path", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${b.c.d"))
		advanceScanner(t, parser, "$")
		expectedError := invalidSubstitutionError("missing closing parenthesis", 1, 9)
		substitution, err := parser.extractSubstitution()
		assertError(t, err, expectedError)
		assertNil(t, substitution)
	})

	t.Run("return trailingPeriodError if the path expression starts with a period '.' ", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${a.}"))
		advanceScanner(t, parser, "$")
		expectedError := trailingPeriodError(1, 6)
		substitution, err := parser.extractSubstitution()
		assertError(t, err, expectedError)
		assertNil(t, substitution)
	})

	t.Run("parse and return a pointer to the substitution", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${b.c}"))
		advanceScanner(t, parser, "$")
		expected := &Substitution{path: "b.c", optional: false}
		substitution, err := parser.extractSubstitution()
		assertNoError(t, err)
		assertDeepEqual(t, substitution, expected)
	})

	t.Run("parse and return a pointer to the optional substitution", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:${?b.c}"))
		advanceScanner(t, parser, "$")
		expected := &Substitution{path: "b.c", optional: true}
		substitution, err := parser.extractSubstitution()
		assertNoError(t, err)
		assertDeepEqual(t, substitution, expected)
	})

	t.Run("keep the periods of the quoted parts of the path in its keys", func(t *testing.T) {
		parser := newParser(strings.NewReader(`a:${b."c.d"e.""}`))
		advanceScanner(t, parser, "$")
		expected := &Substitution{path: `b."c.d"e.""`, optional: false, keys: []string{"b", "c.de", ""}}
		substitution, err := parser.extractSubstitution()
		assertNoError(t, err)
		assertDeepEqual(t, substitution, expected)
	})

	for forbiddenChar := range forbiddenCharacters {
		t.Run(fmt.Sprintf("return error for the forbidden character: %q", forbiddenChar), func(t *testing.T) {
			if forbiddenChar != "`" && forbiddenChar != `"` && forbiddenChar != "}" && forbiddenChar != "#" {
				parser := newParser(strings.NewReader(fmt.Sprintf("a:${b%s}", forbiddenChar)))
				advanceScanner(t, parser, "$")
				expectedError := invalidKeyError(forbiddenChar, 1, 6)
				substitution, err := parser.extractSubstitution()
				assertError(t, err, expectedError)
				assertNil(t, substitution)
			}
		})
	}
}

func TestExtractMultiLineString(t *testing.T) {
	t.Run("extract multi-line string", func(t *testing.T) {
		parser := newParser(strings.NewReader(`a:"""abc"""`))
		advanceScanner(t, parser, `""`)
		got, err := parser.extractMultiLineString()
		assertNoError(t, err)
		assertEquals(t, got, String("abc"))
	})

	t.Run("extract multi-line string with the quotes inside", func(t *testing.T) {
		parser := newParser(strings.NewReader(`a:"""abc"def"""`))
		advanceScanner(t, parser, `""`)
		got, err := parser.extractMultiLineString()
		assertNoError(t, err)
		assertEquals(t, got, String(`abc"def`))
	})

	t.Run("extract multi-line string with ending more than three quotes, extra quotes treated as part of the string", func(t *testing.T) {
		parser := newParser(strings.NewReader(`a:"""abc"""""`))
		advanceScanner(t, parser, `""`)
		got, err := parser.extractMultiLineString()
		assertNoError(t, err)
		assertEquals(t, got, String(`abc""`))
	})

	t.Run("return the unclosedMultiLineStringError if the multi line string is not closed", func(t *testing.T) {
		parser := newParser(strings.NewReader("a: 1\nb: \"\"\"abc\"\nc: 2"))
		advanceScanner(t, parser, `""`)
		got, err := parser.extractMultiLineString()
		assertError(t, err, unclosedMultiLineStringError(2, 4))
		assertEquals(t, got, String(""))
	})
}

func TestMultiLineStringFollowedByOtherTokens(t *testing.T) {
	t.Run("parse the key that follows a multi-line string", func(t *testing.T) {
		got, err := ParseString("a = \"\"\"x\"\"\"\nb = 1\n")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("x"), "b": Int(1)}})
	})

	t.Run("parse the key that follows a multi-line string spanning several lines", func(t *testing.T) {
		got, err := ParseString("a = \"\"\"\n  x\n  \"\"\"\nb = 1\n")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("\n  x\n  "), "b": Int(1)}})
	})

	t.Run("parse the key that follows a multi-line string inside an object", func(t *testing.T) {
		got, err := ParseString("o {\n  a = \"\"\"x\"\"\"\n  b = 1\n}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"o": Object{"a": String("x"), "b": Int(1)}}})
	})

	t.Run("parse the multi-line string followed by the closing brace of an object", func(t *testing.T) {
		got, err := ParseString("o {\n  a = \"\"\"x\"\"\"\n}")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"o": Object{"a": String("x")}}})
	})

	t.Run("parse the multi-line string followed by a comment", func(t *testing.T) {
		got, err := ParseString("a = \"\"\"x\"\"\"\n# note\nb = 1\n")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("x"), "b": Int(1)}})
	})

	t.Run("parse the multi-line string followed by a newline at the end of the file", func(t *testing.T) {
		got, err := ParseString("a = \"\"\"x\"\"\"\n")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("x")}})
	})

	t.Run("parse the multi-line string followed by a comma", func(t *testing.T) {
		got, err := ParseString("a = \"\"\"x\"\"\", b = 1")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": String("x"), "b": Int(1)}})
	})

	t.Run("concatenate the multi-line string with the following quoted string", func(t *testing.T) {
		got, err := ParseString("a = \"\"\"x\"\"\" \"y\"")
		assertNoError(t, err)
		assertEquals(t, got.GetString("a"), "x y")
	})

	for input, want := range map[string]Object{
		`a = foo """x"""`:                     {"a": String("foo x")},
		"a = 1.50\"\"\"x\ny\"\"\" bar, b = 2": {"a": String("1.50x\ny bar"), "b": Int(2)},
		`a = "" """x"""  """y"""`:             {"a": String(" x  y")},
		`a = ${b} """x""", b = 5`:             {"a": String("5 x"), "b": Int(5)},
		`a = [1 """x""", """y""" """z"""]`:    {"a": Array{String("1 x"), String("y z")}},
		"a = foo\n\"\"\"x\"\"\" = 1":          {"a": String("foo"), "x": Int(1)},
	} {
		t.Run("concatenate the multi-line string with the value before it on the same line: "+input, func(t *testing.T) {
			got, err := ParseString(input)
			assertNoError(t, err)
			assertDeepEqual(t, got, &Config{want})
		})
	}

	t.Run("parse the multi-line strings inside an array", func(t *testing.T) {
		got, err := ParseString("a = [\"\"\"x\"\"\", \"\"\"y\"\"\"]")
		assertNoError(t, err)
		assertDeepEqual(t, got, &Config{Object{"a": Array{String("x"), String("y")}}})
	})
}

func TestIsSubstitution(t *testing.T) {
	var testCases = []struct {
		token       string
		peekedToken rune
		expected    bool
	}{
		{"$", '{', true},
		{"a", '{', false},
		{"$", 'a', false},
		{"a", 'b', false},
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("return %v if the token is %q and the peekedToken is %q", tc.expected, tc.token, tc.peekedToken), func(t *testing.T) {
			got := isSubstitution(tc.token, tc.peekedToken)
			assertEquals(t, got, tc.expected)
		})
	}
}

func TestIsUnquotedString(t *testing.T) {
	for forbiddenChar := range forbiddenCharacters {
		t.Run(fmt.Sprintf("return false if the token contains the forbidden character: %q", forbiddenChar), func(t *testing.T) {
			if forbiddenChar != "`" && forbiddenChar != `"` && forbiddenChar != "}" && forbiddenChar != "#" {
				got := isUnquotedString(fmt.Sprintf("aa%sbb", forbiddenChar))
				assertEquals(t, got, false)
			}
		})
	}

	t.Run("return true if the token does not contain any forbidden character", func(t *testing.T) {
		got := isUnquotedString("aaa")
		assertEquals(t, got, true)
	})
}

func TestIsMultiLineString(t *testing.T) {
	var testCases = []struct {
		token       string
		peekedToken rune
		expected    bool
	}{
		{`""`, '"', true},
		{"a", '"', false},
		{`""`, 'a', false},
		{"a", 'b', false},
	}

	for _, tc := range testCases {
		t.Run(fmt.Sprintf("return %v if the token is %q and the peekedToken is %q", tc.expected, tc.token, tc.peekedToken), func(t *testing.T) {
			got := isMultiLineString(tc.token, tc.peekedToken)
			assertEquals(t, got, tc.expected)
		})
	}
}

func TestCheckAndConcatenate(t *testing.T) {
	t.Run("return false if there isn't any value with the given key", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:aa bb"))
		advanceScanner(t, parser, "bb")
		got, err := parser.checkAndConcatenate(Object{"a": String("aa")}, "c")
		assertNoError(t, err)
		assertEquals(t, got, false)
	})

	t.Run("return false if the value with the given is not concatenable", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:[1] bb"))
		advanceScanner(t, parser, "bb")
		got, err := parser.checkAndConcatenate(Object{"a": Array{Int(1)}}, "a")
		assertNoError(t, err)
		assertEquals(t, got, false)
	})

	t.Run("return false if the current token is not concatenable", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:abc 5"))
		advanceScanner(t, parser, "5")
		got, err := parser.checkAndConcatenate(Object{"a": String("abc")}, "5")
		assertNoError(t, err)
		assertEquals(t, got, false)
	})

	t.Run("return the error if any error occurs in the extractValue method", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:abc ${"))
		advanceScanner(t, parser, "$")
		object := Object{"a": String("abc")}
		got, err := parser.checkAndConcatenate(object, "a")
		assertError(t, err, invalidSubstitutionError("missing closing parenthesis", 1, 9))
		assertEquals(t, got, false)
	})

	t.Run("concatenate the value to the previous value if the previous one is a concatenation", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:aa bb cc"))
		advanceScanner(t, parser, "cc")
		whitespace := parser.lastConsumedWhitespaces
		object := Object{"a": concatenation{String("aa"), String(whitespace), String("bb")}}
		got, err := parser.checkAndConcatenate(object, "a")
		assertNoError(t, err)
		assertEquals(t, got, true)
		expected := Object{"a": concatenation{String("aa"), String(whitespace), String("bb"), String(whitespace), String("cc")}}
		assertDeepEqual(t, object, expected)
	})

	t.Run("create a concatenation with the value and the previous value if the previous one is not a concatenation", func(t *testing.T) {
		parser := newParser(strings.NewReader("a:aa bb"))
		advanceScanner(t, parser, "bb")
		object := Object{"a": String("aa")}
		got, err := parser.checkAndConcatenate(object, "a")
		assertNoError(t, err)
		assertEquals(t, got, true)
		expected := Object{"a": concatenation{String("aa"), String(" "), String("bb")}}
		assertEquals(t, object.String(), expected.String())
	})
}

func TestCheckConcatenation(t *testing.T) {
	t.Run("return nil if the value with the given is not concatenable", func(t *testing.T) {
		parser := newParser(strings.NewReader("[1s bb]"))
		advanceScanner(t, parser, "bb")
		got, err := parser.checkConcatenation(Array{Duration(1)})
		assertNoError(t, err)
		assertNil(t, got)
	})

	t.Run("return nil if the current token is not concatenable", func(t *testing.T) {
		parser := newParser(strings.NewReader("[abc 1s]"))
		advanceScanner(t, parser, "1")
		got, err := parser.checkConcatenation(Array{String("abc")})
		assertNoError(t, err)
		assertNil(t, got)
	})

	t.Run("concatenate the value to the previous value if the previous one is a concatenation", func(t *testing.T) {
		parser := newParser(strings.NewReader("[aa bb cc]"))
		advanceScanner(t, parser, "cc")
		whitespace := parser.lastConsumedWhitespaces
		a := concatenation{String("aa"), String(whitespace), String("bb")}
		got, err := parser.checkConcatenation(a)
		assertNoError(t, err)
		expected := concatenation{String("aa"), String(whitespace), String("bb"), String(whitespace), String("cc")}
		assertDeepEqual(t, got, expected)
	})

	t.Run("create a concatenation with the value and the previous value if the previous one is not a concatenation", func(t *testing.T) {
		parser := newParser(strings.NewReader("[aa bb]"))
		advanceScanner(t, parser, "bb")
		got, err := parser.checkConcatenation(String("aa"))
		assertNoError(t, err)
		expected := concatenation{String("aa"), String(" "), String("bb")}
		assertEquals(t, got.String(), expected.String())
	})
}
