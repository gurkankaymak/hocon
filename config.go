package hocon

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Type of an hocon Value
type Type int

// Type constants
const (
	ObjectType Type = iota
	StringType
	ArrayType
	NumberType
	BooleanType
	NullType
	SubstitutionType
	ConcatenationType
	valueWithAlternativeType
)

// Config stores the root of the configuration tree
// and provides an API to retrieve configuration values with the path expressions
type Config struct {
	root Value // a markedRoot if an object in it overrides a value other than an object
}

// String method returns the string representation of the Config object
func (c *Config) String() string {
	if c.root == nil { // a config built in code without a root, which has no values, e.g. &Config{}
		return Object{}.String()
	}

	return c.root.String()
}

// GetRoot method returns the root value of the configuration
func (c *Config) GetRoot() Value {
	if root, ok := c.root.(markedRoot); ok {
		return root.Object
	}

	return c.root
}

// GetObject method finds the value at the given path and returns it as an Object
// returns nil if the value is not found, panics if the value is not an object
func (c *Config) GetObject(path string) Object {
	object, err := c.GetObjectE(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return object
}

// GetObjectE method finds the value at the given path and returns it as an Object
// returns an error if the value is not found or is not an object
func (c *Config) GetObjectE(path string) (Object, error) {
	value := c.Get(path)
	if value == nil {
		return nil, pathNotFoundError(path)
	}

	object, ok := value.(Object)
	if !ok {
		return nil, cannotParseError(value, "Object")
	}

	return object, nil
}

// GetConfig method finds the value at the given path and returns it as a Config
// returns nil if the value is not found, panics if the value is not an object
func (c *Config) GetConfig(path string) *Config {
	config, err := c.GetConfigE(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return config
}

// GetConfigE method finds the value at the given path and returns it as a Config
// returns an error if the value is not found or is not an object
func (c *Config) GetConfigE(path string) (*Config, error) {
	object, err := c.GetObjectE(path)
	if err != nil {
		return nil, err
	}

	marks, _ := c.marks().find(path).(Object)

	return &Config{newRoot(object, marks)}, nil
}

// GetStringMap method finds the value at the given path and returns it as a map[string]Value
// returns nil if the value is not found, panics if the value is not an object
func (c *Config) GetStringMap(path string) map[string]Value {
	return c.GetObject(path)
}

// GetStringMapE method finds the value at the given path and returns it as a map[string]Value
// returns an error if the value is not found or is not an object
func (c *Config) GetStringMapE(path string) (map[string]Value, error) {
	return c.GetObjectE(path)
}

// GetStringMapString method finds the value at the given path and returns it as a map[string]string
// returns nil if the value is not found, panics if the value is not an object
func (c *Config) GetStringMapString(path string) map[string]string {
	stringMap, err := c.GetStringMapStringE(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return stringMap
}

// GetStringMapStringE method finds the value at the given path and returns it as a map[string]string
// returns an error if the value is not found or is not an object
func (c *Config) GetStringMapStringE(path string) (map[string]string, error) {
	object, err := c.GetObjectE(path)
	if err != nil {
		return nil, err
	}

	var m = make(map[string]string, len(object))
	for k, v := range object {
		m[k] = rawString(v)
	}

	return m, nil
}

// GetArray method finds the value at the given path and returns it as an Array
// returns nil if the value is not found, panics if the value is not an array
func (c *Config) GetArray(path string) Array {
	array, err := c.GetArrayE(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return array
}

// GetArrayE method finds the value at the given path and returns it as an Array
// returns an error if the value is not found or is not an array
func (c *Config) GetArrayE(path string) (Array, error) {
	value := c.Get(path)
	if value == nil {
		return nil, pathNotFoundError(path)
	}

	array, ok := value.(Array)
	if !ok {
		return nil, cannotParseError(value, "Array")
	}

	return array, nil
}

// GetIntSlice method finds the value at the given path and returns it as []int
// returns nil if the value is not found, panics if the value is not an array or an element cannot be converted to an int
func (c *Config) GetIntSlice(path string) []int {
	slice, err := c.GetIntSliceE(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return slice
}

// GetIntSliceE method finds the value at the given path and returns it as []int
// returns an error if the value is not found or is not an array, or if an element cannot be converted to an int
func (c *Config) GetIntSliceE(path string) ([]int, error) {
	arr, err := c.GetArrayE(path)
	if err != nil {
		return nil, err
	}

	slice := make([]int, 0, len(arr))

	for _, v := range arr {
		intValue, ok := intOf(v)
		if !ok {
			return nil, cannotParseError(v, "int")
		}

		slice = append(slice, intValue)
	}

	return slice, nil
}

// GetStringSlice method finds the value at the given path and returns it as []string
// returns nil if the value is not found, panics if the value is not an array
func (c *Config) GetStringSlice(path string) []string {
	slice, err := c.GetStringSliceE(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return slice
}

// GetStringSliceE method finds the value at the given path and returns it as []string
// returns an error if the value is not found or is not an array
func (c *Config) GetStringSliceE(path string) ([]string, error) {
	arr, err := c.GetArrayE(path)
	if err != nil {
		return nil, err
	}

	slice := make([]string, 0, len(arr))

	for _, v := range arr {
		slice = append(slice, rawString(v))
	}

	return slice, nil
}

// GetString method finds the value at the given path and returns its raw string content
// (without the hocon quoting), returns empty string if the value is not found
func (c *Config) GetString(path string) string {
	str, _ := c.GetStringE(path)
	return str
}

// GetStringE method finds the value at the given path and returns its raw string content
// (without the hocon quoting), returns an error if the value is not found
func (c *Config) GetStringE(path string) (string, error) {
	value := c.Get(path)
	if value == nil {
		return "", pathNotFoundError(path)
	}

	return rawString(value), nil
}

// GetInt method finds the value at the given path and returns it as an int
// returns zero if the value is not found, panics if the value cannot be converted to an int
func (c *Config) GetInt(path string) int {
	intValue, err := c.GetIntE(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return intValue
}

// GetIntE method finds the value at the given path and returns it as an int
// returns an error if the value is not found or cannot be converted to an int
func (c *Config) GetIntE(path string) (int, error) {
	value := c.Get(path)
	if value == nil {
		return 0, pathNotFoundError(path)
	}

	switch val := value.(type) {
	case String:
		return intFromString(string(val))
	default:
		intValue, ok := intOf(val)
		if !ok {
			return 0, cannotParseError(val, "int")
		}

		return intValue, nil
	}
}

// intOf returns a whole number as an int, also if it is written as a float or a string, e.g. 1e3 or "10"
func intOf(value Value) (int, bool) {
	switch val := value.(type) {
	case String:
		intValue, err := intFromString(string(val))
		return intValue, err == nil
	case Int:
		return int(val), true
	case Float32:
		return intFromFloat(float64(val))
	case Float64:
		return intFromFloat(float64(val))
	default:
		return 0, false
	}
}

func intFromFloat(value float64) (int, bool) {
	return int(value), value == math.Trunc(value) && math.Abs(value) < -math.MinInt
}

func intFromString(text string) (int, error) {
	intValue, err := strconv.Atoi(text)
	if err == nil {
		return intValue, nil
	}

	floatValue, floatErr := strconv.ParseFloat(text, 64)
	if intValue, ok := intFromFloat(floatValue); ok && floatErr == nil && !strings.Contains(text, "_") {
		return intValue, nil
	}

	return 0, err
}

// GetFloat32 method finds the value at the given path and returns it as a float32
// returns float32(0.0) if the value is not found, panics if the value cannot be converted to a float32
func (c *Config) GetFloat32(path string) float32 {
	floatValue, err := c.GetFloat32E(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return floatValue
}

// GetFloat32E method finds the value at the given path and returns it as a float32
// returns an error if the value is not found or cannot be converted to a float32
func (c *Config) GetFloat32E(path string) (float32, error) {
	value := c.Get(path)
	if value == nil {
		return 0, pathNotFoundError(path)
	}

	switch val := value.(type) {
	case Float32:
		return float32(val), nil
	case Float64:
		return float32(val), nil
	case Int:
		return float32(val), nil
	case String:
		floatValue, err := strconv.ParseFloat(string(val), 32)
		if err != nil {
			return 0, err
		}

		return float32(floatValue), nil
	default:
		return 0, cannotParseError(val, "float32")
	}
}

// GetFloat64 method finds the value at the given path and returns it as a float64
// returns 0.0 if the value is not found, panics if the value cannot be converted to a float64
func (c *Config) GetFloat64(path string) float64 {
	floatValue, err := c.GetFloat64E(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return floatValue
}

// GetFloat64E method finds the value at the given path and returns it as a float64
// returns an error if the value is not found or cannot be converted to a float64
func (c *Config) GetFloat64E(path string) (float64, error) {
	value := c.Get(path)
	if value == nil {
		return 0, pathNotFoundError(path)
	}

	switch val := value.(type) {
	case Float64:
		return float64(val), nil
	case Float32:
		return float64(val), nil
	case Int:
		return float64(val), nil
	case String:
		floatValue, err := strconv.ParseFloat(string(val), 64)
		if err != nil {
			return 0, err
		}

		return floatValue, nil
	default:
		return 0, cannotParseError(val, "float64")
	}
}

// GetBoolean method finds the value at the given path and returns it as a bool
// returns false if the value is not found, panics if the value cannot be converted to a bool
func (c *Config) GetBoolean(path string) bool {
	booleanValue, err := c.GetBooleanE(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return booleanValue
}

// GetBooleanE method finds the value at the given path and returns it as a bool
// returns an error if the value is not found or cannot be converted to a bool
func (c *Config) GetBooleanE(path string) (bool, error) {
	value := c.Get(path)
	if value == nil {
		return false, pathNotFoundError(path)
	}

	switch val := value.(type) {
	case Boolean:
		return bool(val), nil
	case String:
		switch val {
		case "true", "yes", "on":
			return true, nil
		case "false", "no", "off":
			return false, nil
		default:
			return false, cannotParseError(val, "boolean")
		}
	default:
		return false, cannotParseError(val, "boolean")
	}
}

// GetDuration method finds the value at the given path and returns it as a time.Duration
// (a number without a unit is in milliseconds), returns 0 if the value is not found,
// panics if the value cannot be converted to a duration
func (c *Config) GetDuration(path string) time.Duration {
	durationValue, err := c.GetDurationE(path)
	if err != nil && !errors.Is(err, ErrPathNotFound) {
		panic(err)
	}

	return durationValue
}

// GetDurationE method finds the value at the given path and returns it as a time.Duration
// (a number without a unit is in milliseconds), returns an error if the value is not found
// or cannot be converted to a duration
func (c *Config) GetDurationE(path string) (time.Duration, error) {
	value := c.Get(path)
	if value == nil {
		return 0, pathNotFoundError(path)
	}

	switch val := value.(type) {
	case Duration:
		return time.Duration(val), nil
	case Int, Float32, Float64, String:
		if duration, ok := durationFromString(rawString(val)); ok {
			return duration, nil
		}
	}

	return 0, cannotParseError(value, "Duration")
}

func durationFromString(text string) (time.Duration, bool) {
	number, unit := splitDuration(strings.TrimFunc(text, isWhitespace))
	number = strings.TrimFunc(number, isWhitespace)
	if unit == 0 || strings.Contains(number, "_") {
		return 0, false
	}

	// Keep integer nanoseconds exact, including both limits of time.Duration.
	if !strings.ContainsAny(number, ".eEpP") {
		value, err := strconv.ParseInt(number, 10, 64)
		if err != nil || value > (1<<63-1)/int64(unit) || value < (-1<<63)/int64(unit) {
			return 0, false
		}

		return time.Duration(value) * unit, true
	}

	value, err := strconv.ParseFloat(number, 64)
	nanos := value * float64(unit)
	if err == nil && nanos >= -1<<63 && nanos < 1<<63 {
		return time.Duration(nanos), true
	}

	return 0, false
}

// Get method finds the value at the given path and returns it without casting to any type
// returns nil if the value is not found
func (c *Config) Get(path string) Value {
	if c.root.Type() != ObjectType {
		return nil
	}

	return c.GetRoot().(Object).find(path)
}

// HasPath method returns true if a value exists at the given path, false otherwise,
// it can be used to validate the configuration before accessing the values
func (c *Config) HasPath(path string) bool {
	return c.Get(path) != nil
}

// WithFallback method returns a new *Config (or the current config, if the given fallback doesn't get used)
// 1. merges the values of the current and fallback *Configs, if the root of both of them are of type Object
// for the same keys current values overrides the fallback values, an object is not merged with the one in the fallback
// if its key has another value before it, e.g. "a = null, a { b = 1 }"
// 2. if any of the *Configs has non-object root then returns the current *Config ignoring the fallback parameter
func (c *Config) WithFallback(fallback *Config) *Config {
	// merged from copies, so that the result does not share any value with the two configs
	if current, ok := c.markedCopy().(Object); ok {
		if fallbackObject, ok := fallback.markedCopy().(Object); ok {
			m := newMerges()
			merged := m.object(fallbackObject, current)

			if !m.hasMarks && c.marks() == nil && fallback.marks() == nil {
				return merged.ToConfig()
			}

			return &Config{newRoot(unmarking{}.unmark(merged))}
		}
	}

	return c
}

// marks returns the marks of the root (see markedRoot), nil if it has none
func (c *Config) marks() Object {
	root, _ := c.root.(markedRoot)
	return root.marks
}

// markedCopy returns a copy of the root with its marks in it
func (c *Config) markedCopy() Value {
	if marks := c.marks(); marks != nil {
		return copyValue(newMerges().mark(c.GetRoot().(Object), marks))
	}

	return copyValue(c.root)
}

// Resolve method resolves the substitutions in the configuration tree, as the hocon spec
// defines: substitutions are looked up in the configuration itself, then in the environment
// variables, unresolved optional substitutions (${?path}) are omitted and string value
// concatenations are flattened. On success it replaces the tree of the config with the
// resolved one and returns the config itself. It returns an error if a required substitution
// cannot be resolved to any value, the config is left unchanged then, so that it can be
// resolved again, e.g. after setting a missing environment variable.
//
// The Parse* functions already return resolved configs, Resolve is meant to be used with
// the ParseStringUnresolved and ParseResourceUnresolved functions, e.g. to resolve
// substitutions with the values of a fallback config:
//
//	config, err := hocon.ParseStringUnresolved(mainConfig)
//	...
//	config, err = config.WithFallback(fallbackConfig).Resolve()
func (c *Config) Resolve() (*Config, error) {
	if c.root == nil { // a config built in code without a root
		return c, nil
	}

	// the resolution modifies the tree it resolves, so a copy is resolved for a failure to leave the config unchanged
	resolved, err := resolveRoot(c.markedCopy())
	if err != nil {
		return nil, err
	}

	c.root = resolved

	return c, nil
}

// Value interface represents a value in the configuration tree, all the value types implements this interface
type Value interface {
	Type() Type
	String() string
	isConcatenable() bool
}

// String represents a string value
type String string

// Type String
func (s String) Type() Type { return StringType }

func (s String) String() string { return renderString(string(s)) }

// renderString renders str as a hocon string, or key, that parses back to the same string: unquoted if it has only
// letters, digits and '-', does not start with a digit or '-' and is not read as anything else, otherwise quoted
func renderString(str string) string {
	if !canBeUnquoted(str) {
		return quoteString(str)
	}

	return str
}

func canBeUnquoted(str string) bool {
	if first, _ := utf8.DecodeRuneInString(str); str == "" || unicode.IsDigit(first) || first == '-' {
		return false
	}

	// the parser reads them as an include, a boolean or null, yes, no, on and off are booleans here too
	for _, prefix := range []string{includeToken, "true", "false", "null"} {
		if strings.HasPrefix(str, prefix) {
			return false
		}
	}

	if isBooleanString(str) {
		return false
	}

	for _, r := range str {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' {
			return false
		}
	}

	return true
}

// quoteString renders str as a quoted hocon string, escaping the characters
// (e.g. '"' and '\') that would otherwise make the result invalid, so that the
// rendered value can be parsed back into the same string. The parser unquotes
// strings with encoding/json, so the quoting here uses the same (JSON) rules.
func quoteString(str string) string {
	var builder strings.Builder
	encoder := json.NewEncoder(&builder)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(str); err != nil {
		return fmt.Sprintf(`"%s"`, str)
	}
	// json.Encoder.Encode appends a trailing newline, drop it.
	return strings.TrimSuffix(builder.String(), "\n")
}

func (s String) isConcatenable() bool { return true }

// rawString returns the content of the given value as a raw string, without the
// quoting that the String method applies when rendering a value as hocon
func rawString(value Value) string {
	if concat, ok := value.(concatenation); ok {
		value = flattenStrings(concat)
	}

	if str, ok := value.(String); ok {
		return string(str)
	}

	return value.String()
}

// valueWithAlternative represents a key that is defined again with a substitution, or with an object
// after a substitution, so which of the values wins is only known once the substitutions are resolved:
// an unresolved optional alternative keeps the original value, an alternative that resolves to an object
// is merged into the original value if that resolves to an object too, any other alternative overrides it
type valueWithAlternative struct {
	value       Value // null if the alternative is an object that overrides a value other than an object
	alternative Value
}

func (s *valueWithAlternative) Type() Type { return valueWithAlternativeType }

func (s *valueWithAlternative) String() string {
	if object, ok := objectOf(s); ok {
		return object.String()
	}

	return fmt.Sprintf("(%s | %s)", s.value, s.alternative.String())
}

func (s *valueWithAlternative) isConcatenable() bool { return false }

// objectOf returns the given value as an object if it is one, also if it overrides a value other than an object
func objectOf(value Value) (Object, bool) {
	if v, ok := value.(*valueWithAlternative); ok && v.value == Value(null) {
		value = v.alternative
	}

	object, ok := value.(Object)

	return object, ok
}

// marked returns the given object with the mark of the given value, if it has one
func marked(object Object, value Value) Value {
	if _, ok := value.(*valueWithAlternative); ok {
		return &valueWithAlternative{value: null, alternative: object}
	}

	return object
}

// markedRoot is a root without its marks, which say that an object overrides a value other than an object,
// and the marks, e.g. "a { b = null, b {} }" for "a { b = null, b { c = 1 }, d = 2 }"
type markedRoot struct {
	Object
	marks Object
}

func newRoot(object, marks Object) Value {
	if len(marks) == 0 {
		return object
	}

	return markedRoot{Object: object, marks: marks}
}

// Object represents an object node in the configuration tree
type Object map[string]Value

// Type Object
func (o Object) Type() Type           { return ObjectType }
func (o Object) isConcatenable() bool { return false }

// String method returns the string representation of the Object, without the undefined values
func (o Object) String() string {
	var builder strings.Builder

	builder.WriteString(objectStartToken)

	for key, value := range o {
		writeDefinitions(&builder, key, value)
	}

	builder.WriteString(objectEndToken)

	return builder.String()
}

// writeDefinitions writes each definition of the key
func writeDefinitions(builder *strings.Builder, key string, value Value) {
	if v, ok := value.(*valueWithAlternative); ok {
		writeDefinitions(builder, key, v.value)
		value = v.alternative
	}

	if isUndefinedValue(value) {
		return
	}

	if builder.Len() > len(objectStartToken) {
		builder.WriteString(", ")
	}

	builder.WriteString(renderString(key))
	builder.WriteString(colonToken)
	builder.WriteString(value.String())
}

// isUndefinedValue reports whether the given value of a config built in code is undefined: nil, or a nil substitution,
// which the resolution omits like an unresolved optional substitution
func isUndefinedValue(value Value) bool {
	return value == nil || value == (*Substitution)(nil)
}

// ToConfig method converts object to *Config
func (o Object) ToConfig() *Config {
	return &Config{o}
}

func (o Object) find(path string) Value {
	keys := strings.Split(path, dotToken)
	size := len(keys)
	lastKey := keys[size-1]
	keysWithoutLast := keys[:size-1]
	object := o

	for _, key := range keysWithoutLast {
		value, ok := object[key]
		if !ok {
			return nil
		}

		subObject, ok := objectOf(value)
		if !ok {
			return nil
		}

		object = subObject
	}

	if subObject, ok := objectOf(object[lastKey]); ok {
		return subObject
	}

	return withoutText(object[lastKey])
}

// copyValue deep-copies the values that the substitution resolution modifies in place
// (objects, arrays, concatenations and values with alternatives), so that resolving a
// config does not modify the configs it was created from; the other values are immutable
// and are returned as they are. An array, object or concatenation that is in more than one
// place of the given value (see containerIDOf) is copied once, and the copy is in all of them.
func copyValue(value Value) Value {
	return copies{}.copy(value)
}

// copies has the copies that copyValue made of the arrays, objects and concatenations
type copies map[containerID]copied

type copied struct {
	container Value // kept with its id, so that its memory is not reused for another container while the id is in use
	copy      Value
}

func (c copies) copy(value Value) Value {
	id, isContainer := containerIDOf(value)
	if isContainer {
		if done, ok := c[id]; ok {
			return done.copy
		}
	}

	var result Value

	switch v := value.(type) {
	case Object:
		object := make(Object, len(v))

		for key, element := range v {
			object[key] = c.copy(element)
		}

		result = object
	case Array:
		array := make(Array, len(v))

		for i, element := range v {
			array[i] = c.copy(element)
		}

		result = array
	case concatenation:
		concat := make(concatenation, len(v))

		for i, element := range v {
			concat[i] = c.copy(element)
		}

		result = concat
	case *valueWithAlternative:
		return &valueWithAlternative{value: c.copy(v.value), alternative: c.copy(v.alternative)}
	default:
		return value
	}

	if isContainer {
		c[id] = copied{container: value, copy: result}
	}

	return result
}

// shallowCopy returns a copy of the given array, object or concatenation that has the same elements
func shallowCopy(container Value) Value {
	switch v := container.(type) {
	case Object:
		object := make(Object, len(v))
		for key, element := range v {
			object[key] = element
		}

		return object
	case Array:
		return append(Array(nil), v...)
	case concatenation:
		return append(concatenation(nil), v...)
	default:
		return container
	}
}

// containerID identifies an array, object or concatenation of a configuration tree. They are references, the resolution
// puts the value of a substitution in every place that refers to it, e.g. the value of a in both elements of
// "b = [${a}, ${a}]", so a walk of a resolved tree handles each one once, as walking it again for each place takes
// exponential time for a chain of such values, e.g. "a1 = [${a0}, ${a0}]", "a2 = [${a1}, ${a1}]" and so on.
type containerID struct {
	pointer uintptr
	length  int // the length of an array or concatenation, -1 for an object
}

// containerIDOf returns the id of the given value, ok is false if it is not an array, object or concatenation, or if it
// is empty. A map that has the id as a key for longer than the value is in use must also keep the value, so that its
// memory is not reused for another value.
func containerIDOf(value Value) (id containerID, ok bool) {
	switch v := value.(type) {
	case Object:
		if len(v) > 0 {
			return containerID{pointer: reflect.ValueOf(v).Pointer(), length: -1}, true
		}
	case Array:
		if len(v) > 0 {
			return containerID{pointer: reflect.ValueOf(v).Pointer(), length: len(v)}, true
		}
	case concatenation:
		if len(v) > 0 {
			return containerID{pointer: reflect.ValueOf(v).Pointer(), length: len(v)}, true
		}
	}

	return containerID{}, false
}

// Array represents an array node in the configuration tree
type Array []Value

// Type Array
func (a Array) Type() Type           { return ArrayType }
func (a Array) isConcatenable() bool { return false }

// String method returns the string representation of the Array, without the undefined values
func (a Array) String() string {
	var builder strings.Builder

	builder.WriteString(arrayStartToken)

	separator := ""
	for _, value := range a {
		if isUndefinedValue(value) {
			continue
		}

		builder.WriteString(separator)
		builder.WriteString(value.String())

		separator = commaToken
	}

	builder.WriteString(arrayEndToken)

	return builder.String()
}

// Int represents an Integer value
type Int int

// Type Number
func (i Int) Type() Type           { return NumberType }
func (i Int) String() string       { return strconv.Itoa(int(i)) }
func (i Int) isConcatenable() bool { return true }

// Float32 represents a Float32 value
type Float32 float32

// Type Number
func (f Float32) Type() Type           { return NumberType }
func (f Float32) String() string       { return strconv.FormatFloat(float64(f), 'g', -1, 32) }
func (f Float32) isConcatenable() bool { return true }

// Float64 represents a Float64 value
type Float64 float64

// Type Number
func (f Float64) Type() Type           { return NumberType }
func (f Float64) String() string       { return strconv.FormatFloat(float64(f), 'g', -1, 64) }
func (f Float64) isConcatenable() bool { return true }

// Boolean represents bool value
type Boolean bool

func newBooleanFromString(value string) Boolean {
	switch value {
	case "true", "yes", "on":
		return true
	case "false", "no", "off":
		return false
	default:
		panic(fmt.Sprintf("cannot parse value: %s to Boolean!", value))
	}
}

// Type Boolean
func (b Boolean) Type() Type           { return BooleanType }
func (b Boolean) String() string       { return strconv.FormatBool(bool(b)) }
func (b Boolean) isConcatenable() bool { return true }

// Substitution refers to another value in the configuration tree
type Substitution struct {
	path     string
	optional bool
	// the keys of the path if it has a quoted part, which can contain periods, e.g. a and b.c for ${a."b.c"},
	// a path without one is split at the periods
	keys []string
	// the number of keys at the start of the path that an include inside an object adds to the path of a substitution
	// of the included file: it refers to that object first, then to the root of the config
	prefix int
}

// substitutionOf returns the substitution with the given keys, its path quotes the keys with special characters
func substitutionOf(keys []string, optional bool) *Substitution {
	quoted := make([]string, len(keys))
	needsKeys := false

	for i, key := range keys {
		quoted[i] = key
		if key == "" || strings.TrimFunc(key, isAdjacentKeyRune) != "" {
			quoted[i], needsKeys = quoteString(key), true
		}
	}

	substitution := &Substitution{path: strings.Join(quoted, dotToken), optional: optional}
	if needsKeys {
		substitution.keys = append([]string(nil), keys...) // the path cannot be split at the periods
	}

	return substitution
}

// unprefixed returns the substitution with the path that the included file has
func (s *Substitution) unprefixed() *Substitution {
	return substitutionOf(s.pathKeys()[s.prefix:], s.optional)
}

// Type Substitution
func (s *Substitution) Type() Type           { return SubstitutionType }
func (s *Substitution) isConcatenable() bool { return true }

// pathKeys returns the keys of the path of the substitution
func (s *Substitution) pathKeys() []string {
	if s.keys != nil {
		return s.keys
	}

	return strings.Split(s.path, dotToken)
}

// String method returns the string representation of the Substitution
func (s *Substitution) String() string {
	var builder strings.Builder

	builder.WriteString("${")

	if s.optional {
		builder.WriteString("?")
	}

	builder.WriteString(s.path)
	builder.WriteString("}")

	return builder.String()
}

// Null represents a null value
type Null string

const null Null = "null"

// Type Null
func (n Null) Type() Type           { return NullType }
func (n Null) String() string       { return string(null) }
func (n Null) isConcatenable() bool { return true }

// Duration represents a duration value
type Duration time.Duration

// Type Duration
func (d Duration) Type() Type           { return StringType }
func (d Duration) isConcatenable() bool { return true }

// durationUnits are the units that Duration.String uses, from the largest one
var durationUnits = []struct {
	name string
	size time.Duration
}{{"d", 24 * time.Hour}, {"h", time.Hour}, {"m", time.Minute}, {"s", time.Second}, {"ms", time.Millisecond}, {"us", time.Microsecond}}

// String returns the duration as the parser reads it back: a whole number of the largest unit that divides it, e.g.
// "90m" for an hour and a half, which time.Duration.String gives as "1h30m0s", not a duration in hocon
func (d Duration) String() string {
	duration := time.Duration(d)
	if duration == 0 {
		return "0s"
	}

	for _, unit := range durationUnits {
		if duration%unit.size == 0 {
			return strconv.FormatInt(int64(duration/unit.size), 10) + unit.name
		}
	}

	return strconv.FormatInt(int64(duration), 10) + "ns"
}

// literal is a number, boolean or duration that is written differently from what its String method returns, e.g. 1.10,
// 1e3, 007, on or 60s: a concatenation uses its text. It is a part of a concatenation or the value of a field, as a
// substitution in a concatenation can refer to that field, e.g. "a = 2.10" and "b = ${a}.4". A resolved config does not
// have any literals, normalize replaces them with their values.
type literal struct {
	Value
	text string
}

func (l literal) String() string { return l.text }

// withoutText returns the value of a literal, and any other value as it is
func withoutText(value Value) Value {
	if l, ok := value.(literal); ok {
		return l.Value
	}

	return value
}

type concatenation Array

func (c concatenation) Type() Type           { return ConcatenationType }
func (c concatenation) isConcatenable() bool { return true }
func (c concatenation) containsObject() bool {
	for _, value := range c {
		if _, ok := objectOf(value); ok {
			return true
		}
	}

	return false
}

func (c concatenation) containsArray() bool {
	for _, value := range c {
		if value != nil && value.Type() == ArrayType {
			return true
		}
	}

	return false
}

// String joins neighbouring simple values
func (c concatenation) String() string {
	var parts []concatenation

	for _, value := range c {
		if isUndefinedValue(value) {
			continue
		}

		if last := len(parts) - 1; last >= 0 && isSimpleValue(value) && isSimpleValue(parts[last][0]) {
			parts[last] = append(parts[last], value)
		} else {
			parts = append(parts, concatenation{value})
		}
	}

	var builder strings.Builder

	for i, part := range parts {
		value := part[0]
		if len(part) > 1 {
			value = flattenStrings(part)
		}

		text := value.String()
		if i > 0 && i < len(parts)-1 && isUnquotedWhitespace(value) {
			text = rawString(value) // an object cannot be followed by a quoted string
		}

		builder.WriteString(text)
	}

	return builder.String()
}

// isUnquotedWhitespace reports whether the given value needs no quotes between two other values, unlike "" and newlines
func isUnquotedWhitespace(value Value) bool {
	str, ok := value.(String)
	return ok && str != "" && isWhitespaceString(str) && !strings.ContainsAny(string(str), "\r\n")
}
