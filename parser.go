package hocon

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/scanner"
	"time"
	"unicode"
)

const (
	equalsToken      = "="
	commaToken       = ","
	colonToken       = ":"
	dotToken         = "."
	objectStartToken = "{"
	objectEndToken   = "}"
	arrayStartToken  = "["
	arrayEndToken    = "]"
	includeToken     = "include"
	commentToken     = "#"
)

var forbiddenCharacters = map[string]bool{
	"$": true, `"`: true, objectStartToken: true, objectEndToken: true, arrayStartToken: true, arrayEndToken: true,
	colonToken: true, equalsToken: true, commaToken: true, "+": true, commentToken: true, "`": true, "^": true, "?": true,
	"!": true, "@": true, "*": true, "&": true, `\`: true,
}

type parser struct {
	scanner                 *scanner.Scanner
	currentRune             rune
	lastConsumedWhitespaces string // used in concatenation not to lose whitespaces between values
	filepath                string
	rootDir                 string   // directory of the top-level parsed file, the classpath() includes are resolved against it
	lastText                string   // the text of the last number, boolean or duration extracted, which a concatenation uses
	lastLine                int      // the line on which the token before the current one ends
	path                    []string // the keys of the field whose value is being parsed
	includePrefix           []string // the path of the object that the parsed file is included in
	keyRest                 string   // the start of the next key if the scanner read it as part of a number, e.g. "5" in "1.5 = a"
	includeChain            []string // the files from the top-level one to the parsed one, each includes the next one
}

func newParser(src io.Reader) *parser {
	s := newScanner(src)
	currWd := "."

	return &parser{scanner: s, filepath: currWd, rootDir: currWd}
}

func newFileParser(filePath string) (*parser, error) {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("could not parse resource: %w", err)
	}

	s := newScanner(bytes.NewReader(content))

	return &parser{scanner: s, filepath: filePath, rootDir: path.Dir(filePath), includeChain: []string{filePath}}, nil
}

func newScanner(src io.Reader) *scanner.Scanner {
	s := new(scanner.Scanner)
	s.Init(src)
	s.Whitespace ^= 1<<'\t' | 1<<' '                       // do not skip tabs and spaces
	s.Mode &^= scanner.ScanComments | scanner.SkipComments // do not treat the go comments ('//' and '/* */') as comments, hocon comments ('#' and '//') are handled by the parser
	s.Mode &^= scanner.ScanChars                           // an apostrophe is an ordinary character of an unquoted string
	s.Error = func(*scanner.Scanner, string) {}            // do not print errors to stderr
	s.IsIdentRune = func(ch rune, i int) bool {
		return ch == '_' || ch == '-' && i > 0 || unicode.IsLetter(ch) || unicode.IsDigit(ch) && i > 0
	}

	return s
}

// ParseString function parses the given hocon string, creates the configuration tree and
// returns a pointer to the Config, returns a ParseError if any error occurs while parsing
func ParseString(input string) (*Config, error) {
	parser := newParser(strings.NewReader(input))
	return parser.parse()
}

// ParseStringUnresolved parses the given hocon string like ParseString, but does not
// resolve the substitutions, so that the values of another config (e.g. a fallback config)
// can be used to resolve them later with the Resolve method:
//
//	config, err := hocon.ParseStringUnresolved(mainConfig)
//	...
//	config, err = config.WithFallback(fallbackConfig).Resolve()
func ParseStringUnresolved(input string) (*Config, error) {
	parser := newParser(strings.NewReader(input))
	return parser.parseUnresolved()
}

// ParseResource parses the resource at the given path, creates the configuration tree and
// returns a pointer to the Config, returns the error if any error occurs while parsing
func ParseResource(path string) (*Config, error) {
	parser, err := newFileParser(path)
	if err != nil {
		return nil, err
	}

	return parser.parse()
}

// ParseResourceUnresolved parses the resource at the given path like ParseResource,
// but does not resolve the substitutions, so that the values of another config
// (e.g. a fallback config) can be used to resolve them later with the Resolve method
func ParseResourceUnresolved(path string) (*Config, error) {
	parser, err := newFileParser(path)
	if err != nil {
		return nil, err
	}

	return parser.parseUnresolved()
}

func (p *parser) parse() (*Config, error) {
	config, err := p.parseUnresolved()
	if err != nil {
		return nil, err
	}

	if config.root, err = resolveRoot(config.root); err != nil {
		return nil, err
	}

	return config, nil
}

// resolveRoot resolves the given root, an object or an array, and returns the resolved one: the substitutions of an
// array have no object to refer to, so only the environment variables can define them
func resolveRoot(root Value) (Value, error) {
	object, _ := root.(Object)
	if err := resolveSubstitutions(object, root); err != nil {
		return nil, err
	}

	return normalize(root)
}

func (p *parser) parseUnresolved() (*Config, error) {
	p.advance()
	p.consumeComments()

	if p.scanner.TokenText() == arrayStartToken {
		array, err := p.extractArray()
		if err != nil {
			return nil, err
		}

		p.consumeComments()

		if token := p.scanner.TokenText(); token != "" {
			return nil, invalidArrayError("invalid token "+token, p.scanner.Line, p.scanner.Column)
		}

		return &Config{root: array}, nil
	}

	object, err := p.extractRootObject()
	if err != nil {
		return nil, err
	}

	return &Config{root: object}, nil
}

// extractRootObject returns an error if anything other than comments follows the object
func (p *parser) extractRootObject() (Object, error) {
	object, err := p.extractObject()
	if err != nil {
		return nil, err
	}

	p.consumeComments()

	if token := p.scanner.TokenText(); token != "" {
		return nil, invalidObjectError("invalid token "+token, p.scanner.Line, p.scanner.Column)
	}

	return object, nil
}

func (p *parser) advance() {
	p.lastLine = p.scanner.Pos().Line
	p.currentRune = p.scanner.Scan()

	var builder strings.Builder

	for p.currentRune == '\t' || p.currentRune == ' ' {
		builder.WriteRune(p.currentRune)
		p.currentRune = p.scanner.Scan()
	}

	p.lastConsumedWhitespaces = builder.String()
}

func resolveSubstitutions(root Object, valueOptional ...Value) error {
	err := resolveAcyclicSubstitutions(root, newResolution(), valueOptional...)
	if err != nil {
		return err
	}

	if valueOptional == nil {
		if _, err := normalize(root); err != nil {
			return err
		}
	}

	return nil
}

// resolution is the state of the resolution of the substitutions of a configuration tree
type resolution struct {
	lookBacks map[*valueWithAlternative]bool // the keys that refer to their previous values at the moment (see lookBack)
	// the substitutions that are being resolved, and the ids of the arrays, objects and concatenations that are (see
	// containerIDOf), with the number of the keys that referred to their previous values when each was reached (see visit)
	visited map[interface{}]int
	// the arrays, objects and concatenations whose substitutions are all resolved (see containerIDOf), a value that
	// more than one substitution refers to is not walked again for each of them, which would take exponential time for
	// a chain of such values, e.g. "a1 = [${a0}, ${a0}]", "a2 = [${a1}, ${a1}]" and so on
	resolved map[containerID]Value
}

func newResolution() *resolution {
	return &resolution{
		lookBacks: map[*valueWithAlternative]bool{},
		visited:   map[interface{}]int{},
		resolved:  map[containerID]Value{},
	}
}

func resolveAcyclicSubstitutions(root Object, r *resolution, valueOptional ...Value) error {
	var value Value
	if valueOptional == nil {
		value = root
	} else {
		value = valueOptional[0]
	}

	switch v := value.(type) {
	case Array:
		for i, value := range v {
			err := processSubstitution(root, value, r, func(foundValue Value) { v[i] = foundValue })
			if err != nil {
				return err
			}
		}
	case concatenation:
		for i, value := range v {
			err := processSubstitution(root, value, r, func(foundValue Value) { v[i] = foundValue })
			if err != nil {
				return err
			}
		}
	case Object:
		// in a fixed order, as the values of the substitutions in a cycle depend on the one that is resolved first
		keys := make([]string, 0, len(v))
		for key := range v {
			keys = append(keys, key)
		}

		sort.Strings(keys)

		for _, key := range keys {
			err := processSubstitution(root, v[key], r, func(foundValue Value) { v[key] = foundValue })
			if err != nil {
				return err
			}
		}
	default:
		return invalidValueError("substitutions are only allowed in field values and array elements", 0, 0)
	}

	return nil
}

func processSubstitution(root Object, value Value, r *resolution, resolveFunc func(value Value)) error {
	if value == nil {
		// an optional substitution that was already resolved to "undefined" while resolving
		// another reference to the same array, object or concatenation
		return nil
	}

	if value == (*Substitution)(nil) {
		// a nil substitution, which only a config built in code can have, is undefined like a nil value
		resolveFunc(nil)
		return nil
	}

	if d, ok := value.(definition); ok {
		defer r.lookBack(d.key)()

		resolveFunc(d.Value)
		return processSubstitution(root, d.Value, r, resolveFunc)
	}

	if valueType := value.Type(); valueType == SubstitutionType {
		processed, err := processSubstitutionType(root, value.(*Substitution), r)
		if err != nil {
			return err
		}
		resolveFunc(processed)
		return nil
	} else if valueType == valueWithAlternativeType {
		return processValueWithAlternative(root, value.(*valueWithAlternative), r, resolveFunc)
	} else if valueType == ObjectType || valueType == ArrayType || valueType == ConcatenationType {
		return resolveContainer(root, value, r, resolveFunc)
	}

	return nil
}

// resolveContainer resolves the substitutions in the given array, object or concatenation, in place. If a key inside it
// refers to its previous value at the moment (see lookBack) the container has another value for the reference that
// reached it, which is resolved in a copy, e.g. a is { k = 1 } for ${?a} in "a = { k = 1, k = ${?a} }", which makes a
// { k = { k = 1 } }. A container that is reached again from inside itself without such a key is a cycle.
func resolveContainer(root Object, container Value, r *resolution, resolveFunc func(value Value)) error {
	id, ok := containerIDOf(container)
	if !ok {
		return nil // it is empty
	}

	if _, resolved := r.resolved[id]; resolved {
		return nil
	}

	looksBack := r.looksBackIn(container)

	if _, isInsideItself := r.visited[id]; isInsideItself && !looksBack {
		return &cycleError{}
	}

	done, ok := r.visit(id)
	if !ok {
		return &cycleError{}
	}

	defer done()

	if looksBack {
		container = shallowCopy(container)
	}

	if err := resolveAcyclicSubstitutions(root, r, container); err != nil {
		return err
	}

	id, _ = containerIDOf(container) // a copy has another id
	r.resolved[id] = container

	resolveFunc(container)

	return nil
}

// processValueWithAlternative resolves the alternative first: if it is undefined (an unresolved optional
// substitution, or a concatenation of only such substitutions) the original value is resolved instead,
// if it resolves to an object it is merged into the original value when that resolves to an object too,
// otherwise it overrides the original value, which is not resolved
func processValueWithAlternative(root Object, withAlternative *valueWithAlternative, r *resolution, resolveFunc func(value Value)) error {
	if previous, ok := r.previousForSelfReference(withAlternative); ok {
		resolveFunc(previous)
		return processSubstitution(root, previous, r, resolveFunc)
	}

	alternative := newDefinition(withAlternative)

	if err := processSubstitution(root, alternative, r, func(v Value) { alternative = v }); err != nil {
		return err
	}

	if isUndefined(alternative) {
		// fall back to the original value, which may itself be or contain a substitution
		resolveFunc(withAlternative.value)
		return processSubstitution(root, withAlternative.value, r, resolveFunc)
	}

	if !isObjectValue(alternative) {
		resolveFunc(alternative)
		return nil
	}

	value := withAlternative.value
	if err := processSubstitution(root, value, r, func(v Value) { value = v }); err != nil {
		return err
	}

	switch {
	case isUndefined(value):
		resolveFunc(alternative)
	case isObjectValue(value) && withAlternative.resets != Value(null):
		resolveFunc(appendWithResets(concatenation{value}, alternative, withAlternative.resets))
	default:
		resolveFunc(&valueWithAlternative{value: null, alternative: alternative})
	}

	return nil
}

// lookBack makes the references to the given key refer to its previous value until the returned function is called, to
// resolve the self-references in its new definition (a key that refers to itself, e.g. "path = ${path} [/usr/bin]") as
// the hocon spec defines. It does nothing if the key is nil, or already looks back.
func (r *resolution) lookBack(key *valueWithAlternative) (done func()) {
	if key == nil || r.lookBacks[key] {
		return func() {}
	}

	r.lookBacks[key] = true

	return func() { delete(r.lookBacks, key) }
}

// looksBackIn reports whether a key inside the given value refers to its previous value at the moment (see lookBack)
func (r *resolution) looksBackIn(value Value) bool {
	return len(r.lookBacks) > 0 && r.looksBackInAny(map[containerID]bool{}, value)
}

// looksBackInAny is looksBackIn for more than one value, it checks each array, object or concatenation once, as the values
// can share them (see containerIDOf)
func (r *resolution) looksBackInAny(checked map[containerID]bool, values ...Value) bool {
	for _, value := range values {
		if id, ok := containerIDOf(value); ok {
			if _, resolved := r.resolved[id]; resolved || checked[id] {
				continue
			}

			checked[id] = true
		}

		switch v := value.(type) {
		case Object:
			for _, element := range v {
				if r.looksBackInAny(checked, element) {
					return true
				}
			}
		case Array:
			if r.looksBackInAny(checked, v...) {
				return true
			}
		case concatenation:
			if r.looksBackInAny(checked, v...) {
				return true
			}
		case *valueWithAlternative:
			if r.lookBacks[v] || r.looksBackInAny(checked, v.value, v.alternative) {
				return true
			}
		}
	}

	return false
}

// previousForSelfReference returns the previous value of the key that a reference reaching the given value with
// alternative refers to, if it is a self-reference. A key defined more than once has a chain of values with alternative
// (the value of each one is the previous definition), the reference refers to the previous value of the earliest one
// that looks back, skipping the later definitions of the key. It is returned directly, as going through the ones that
// look back one by one would take a deep stack for a key with hundreds of definitions.
func (r *resolution) previousForSelfReference(withAlternative *valueWithAlternative) (previous Value, ok bool) {
	if len(r.lookBacks) == 0 {
		return nil, false
	}

	for current := withAlternative; current != nil; current, _ = current.value.(*valueWithAlternative) {
		if r.lookBacks[current] {
			previous, ok = current.value, true
		}
	}

	return previous, ok
}

// definition is a value in one of the definitions of a key: the new value of a key that is defined again, or a value
// that lookupPath found inside it. The key also looks back to its previous value (see lookBack) while the found value is
// resolved, which is after the lookup, e.g. while ${?v.a} [2] is resolved for w in "v = { a = [1] }",
// "v = ${?x} { a = ${?v.a} [2] }" and "w = ${v.a}", as ${?v.a} would refer to the definition it is in otherwise.
type definition struct {
	Value
	key *valueWithAlternative // nil if no key looks back
}

// newDefinition returns the alternative of the given value with alternative, in which the references to the key look
// back to its previous value if they are self-references
func newDefinition(withAlternative *valueWithAlternative) Value {
	if isSelfReferentialPosition(withAlternative.alternative) {
		return definition{Value: withAlternative.alternative, key: withAlternative}
	}

	return definition{Value: withAlternative.alternative}
}

// isSelfReferentialPosition reports whether a reference to the key in the given new value of the key is a
// self-reference: when the value is a substitution or a concatenation, while a reference inside an object
// (e.g. "a = { b = ${a} }") is a cycle, as the hocon spec defines
func isSelfReferentialPosition(alternative Value) bool {
	switch alternative.(type) {
	case *Substitution, concatenation:
		return true
	default:
		return false
	}
}

// isObjectValue reports whether the given resolved value is an object, or a concatenation
func isObjectValue(value Value) bool {
	switch v := value.(type) {
	case Object, *valueWithAlternative: // only a mark is left of them after the resolution
		return true
	case concatenation:
		for _, element := range v {
			if isObjectValue(element) {
				return true
			}
		}
	}

	return false
}

func processSubstitutionType(root Object, substitution *Substitution, r *resolution) (Value, error) {
	done, ok := r.visit(substitution)
	if !ok {
		return nil, &cycleError{substitution: substitution}
	}

	defer done()

	foundValue, err := lookupPath(root, root, substitution.pathKeys(), r)
	if err == nil && foundValue != nil {
		err = processSubstitution(root, foundValue, r, func(v Value) { foundValue = v })
	}

	if err != nil {
		// nil for an optional substitution that is part of a cycle, which is undefined
		return nil, handleCycle(substitution, err)
	}

	if isObjectValue(foundValue) {
		return concatenation{foundValue}, nil // normalize leaves out its marks, which belong to the place of the object
	}

	if !isUndefined(foundValue) {
		return foundValue, nil
	}
	// the path is not defined, or its value is itself an unresolved optional substitution or a concatenation
	// of only such substitutions, fall back to the path from the root of the config for a substitution of a file
	// included in an object (see Substitution.prefix), then to the environment variable

	if substitution.prefix > 0 {
		return processSubstitutionType(root, substitution.unprefixed(), r)
	}

	if env, ok := os.LookupEnv(strings.Join(substitution.pathKeys(), dotToken)); ok {
		return String(env), nil
	}

	if !substitution.optional {
		return nil, errors.New("could not resolve substitution: " + substitution.String() + " to a value")
	}

	return nil, nil
}

// visit marks the given substitution, or id of an array, object or concatenation, as being resolved until the returned
// function is called. It returns false for one that already is being resolved, which is a cycle, unless more keys refer
// to their previous values now (see lookBack), as it can have another value then, e.g. ${b} refers to 1 when it is
// reached again through ${a} in "a = ${b}", "b = 1" and "b = ${a}".
func (r *resolution) visit(id interface{}) (done func(), ok bool) {
	lookBacks, isInsideItself := r.visited[id]
	if isInsideItself && lookBacks == len(r.lookBacks) {
		return nil, false
	}

	r.visited[id] = len(r.lookBacks)

	return func() {
		if isInsideItself {
			r.visited[id] = lookBacks
		} else {
			delete(r.visited, id)
		}
	}, true
}

// cycleError is the error of a substitution, or an array, object or concatenation, that is already being resolved (a
// cycle), it is handled by the substitution whose lookup reached it (see handleCycle)
type cycleError struct {
	substitution *Substitution // nil for the other values, handleCycle sets it to the substitution that reached the value
}

func (e *cycleError) Error() string {
	return "detected substitution cycle: " + e.substitution.String()
}

// handleCycle returns the error of the lookup of the given substitution after handling a cycle as the Lightbend config
// library does: an optional substitution that is part of a cycle is undefined (no error), without the fallback to the
// environment variable, e.g. b in "a = { b = ${?a} }", while for a required one the cycle stays an error, which the
// substitutions that refer to this one do not handle again
func handleCycle(substitution *Substitution, err error) error {
	var cycle *cycleError
	if !errors.As(err, &cycle) {
		return err
	}

	if substitution.optional {
		return nil
	}

	if cycle.substitution == nil {
		cycle.substitution = substitution
	}

	return errors.New(cycle.Error())
}

// lookupPath returns the (not yet resolved) value at the given keys inside the given value, following the values on
// the way as they would be resolved, but without resolving any of them, so a path can also refer to a sibling value
// that is defined through the same substitution, e.g. ${service.host} inside "service = ${base} { url = ${service.host} }":
//   - a substitution is followed to the value it refers to, a missing required one is an error
//   - a value with alternative is looked into as it resolves: the alternative if it is defined, merged into the
//     original value if it is an object
//   - the object parts of a concatenation are searched as they are merged after the resolution
//
// when more than one value is found at the keys, the later values override (or merge into) the earlier ones
func lookupPath(root Object, value Value, keys []string, r *resolution) (Value, error) {
	if len(keys) == 0 || value == nil {
		return value, nil
	}

	switch v := value.(type) {
	case Object:
		return lookupPath(root, v[keys[0]], keys[1:], r)
	case *Substitution:
		if v == nil { // undefined, see processSubstitution
			return nil, nil
		}

		done, ok := r.visit(v)
		if !ok {
			return nil, &cycleError{substitution: v}
		}

		defer done()

		target, kind, err := substitutionTarget(root, v, r)
		if err != nil || kind != objectValue {
			return nil, handleCycle(v, err)
		}

		found, err := lookupPath(root, target, keys, r)
		if err != nil {
			return nil, handleCycle(v, err)
		}

		return found, nil
	case *valueWithAlternative:
		if previous, ok := r.previousForSelfReference(v); ok {
			return lookupPath(root, previous, keys, r)
		}

		kind, err := kindOf(root, newDefinition(v), r)
		if err != nil {
			return nil, err
		}

		switch kind {
		case undefinedValue:
			return lookupPath(root, v.value, keys, r)
		case objectValue:
			return lookupValueWithObjectAlternative(root, v, keys, r)
		default:
			return nil, nil // the alternative overrides the original value with a value that has no keys
		}
	case concatenation:
		var found, resets Value

		for _, element := range v {
			if ofNext, ok := element.(resetKeys); ok {
				resets = resetsAt(ofNext.Object, keys)
				continue
			}

			elementValue, err := lookupPath(root, element, keys, r)
			if err != nil {
				return nil, err
			}

			found, resets = overriddenBy(found, elementValue, resets), nil
		}

		return found, nil
	case definition:
		defer r.lookBack(v.key)()

		found, err := lookupPath(root, v.Value, keys, r)
		if err != nil || found == nil {
			return nil, err
		}

		return definition{Value: found, key: v.key}, nil
	default:
		return nil, nil // a value other than an object has no keys
	}
}

// overriddenBy returns the value at a path that has the given values in two definitions of a key on the path, or in two
// objects of a concatenation: the later one overrides, or is merged into, the earlier one, except into the given resets
// (see resetsAt). Each of them can be nil.
func overriddenBy(earlier, later, resets Value) Value {
	if earlier == nil || later == nil && resets == Value(null) {
		return later
	}

	if later == nil {
		return earlier
	}

	// wrapped, as they are not two definitions of one key, the later one does not look back to the earlier one
	return &valueWithAlternative{value: definition{Value: earlier}, alternative: definition{Value: later}, resets: resets}
}

// valueKind is what a value resolves to, as far as looking into it is concerned
type valueKind int

const (
	undefinedValue valueKind = iota // an unresolved optional substitution, or a concatenation of only such values
	objectValue                     // an object, or a concatenation that is merged into one
	otherValue
)

// kindOf returns what the given value resolves to, following its substitutions without resolving it
func kindOf(root Object, value Value, r *resolution) (valueKind, error) {
	switch v := value.(type) {
	case nil:
		return undefinedValue, nil
	case Object:
		return objectValue, nil
	case *Substitution:
		if v == nil { // undefined, see processSubstitution
			return undefinedValue, nil
		}

		done, ok := r.visit(v)
		if !ok {
			return undefinedValue, &cycleError{substitution: v}
		}

		defer done()

		_, kind, err := substitutionTarget(root, v, r)
		if err != nil {
			return undefinedValue, handleCycle(v, err)
		}

		return kind, nil
	case *valueWithAlternative:
		if previous, ok := r.previousForSelfReference(v); ok {
			return kindOf(root, previous, r)
		}

		kind, err := kindOf(root, newDefinition(v), r)
		if err != nil || kind != undefinedValue {
			return kind, err
		}

		return kindOf(root, v.value, r)
	case definition:
		defer r.lookBack(v.key)()

		return kindOf(root, v.Value, r)
	case concatenation:
		kind := undefinedValue

		for _, element := range v {
			elementKind, err := kindOf(root, element, r)
			if err != nil || elementKind == objectValue {
				return elementKind, err
			}

			if elementKind == otherValue {
				kind = otherValue
			}
		}

		return kind, nil
	default:
		return otherValue, nil
	}
}

// lookupValueWithObjectAlternative looks into a value with alternative whose alternative is an object, which is merged
// into the original value: the later values found in the alternative override (or merge into) the ones in the original
// value, the self-references in the alternative refer to the previous value of the key (see processValueWithAlternative)
func lookupValueWithObjectAlternative(root Object, withAlternative *valueWithAlternative, keys []string, r *resolution) (Value, error) {
	found, err := lookupPath(root, withAlternative.value, keys, r)
	if err != nil {
		return nil, err
	}

	foundInAlternative, err := lookupPath(root, newDefinition(withAlternative), keys, r)
	if err != nil {
		return nil, err
	}

	return overriddenBy(found, foundInAlternative, resetsAt(withAlternative.resets, keys)), nil
}

// substitutionTarget returns the value the given substitution refers to and what that resolves to: the value in the
// configuration if it is defined there, otherwise the environment variable, and a missing required substitution is an
// error. The caller marks the substitution as visited.
func substitutionTarget(root Object, substitution *Substitution, r *resolution) (Value, valueKind, error) {
	target, err := lookupPath(root, root, substitution.pathKeys(), r)
	if err != nil {
		return nil, undefinedValue, err
	}

	kind, err := kindOf(root, target, r)
	if err != nil || kind != undefinedValue {
		return target, kind, err
	}

	if substitution.prefix > 0 {
		// the target is the substitution with the path from the root of the config (see Substitution.prefix)
		unprefixed := substitution.unprefixed()
		kind, err := kindOf(root, unprefixed, r)

		return unprefixed, kind, err
	}

	if env, ok := os.LookupEnv(strings.Join(substitution.pathKeys(), dotToken)); ok {
		return String(env), otherValue, nil
	}

	if !substitution.optional {
		return nil, undefinedValue, errors.New("could not resolve substitution: " + substitution.String() + " to a value")
	}

	return nil, undefinedValue, nil
}

// isUndefined reports whether normalize removes the given resolved value: an unresolved optional
// substitution (nil) or a concatenation made only of such values, e.g. the value of b in
// "b = ${?x}${?y}" or in "b = ${?x}\nb = ${?y}" when neither x nor y is defined, while an empty
// string is a value, e.g. b in "b = ""${?x}" is "" as in the Lightbend config library
func isUndefined(value Value) bool {
	switch v := value.(type) {
	case nil:
		return true
	case concatenation:
		for _, element := range v {
			if !isUndefined(element) {
				return false
			}
		}

		return true
	default:
		return false
	}
}

// normalize removes the values of the unresolved optional substitutions
// (fields, array elements and concatenation parts whose value is an undefined ${?path})
// from the configuration tree, as the hocon spec requires them to be omitted, and
// resolves the remaining concatenations: objects are merged, arrays are appended
// and string values are flattened into single String values
func normalize(value Value) (Value, error) {
	n := &normalization{done: map[containerID]normalized{}, unmarking: unmarking{}}

	result, err := n.normalize(value)
	if err != nil {
		return nil, err
	}

	if object, ok := result.(Object); ok && n.hasMarks {
		return newRoot(n.unmark(object)), nil
	}

	return result, nil
}

// normalization has the results of normalize for the arrays, objects and concatenations it has normalized (see
// containerIDOf), a value that the resolution put in more than one place is normalized once
type normalization struct {
	unmarking
	done     map[containerID]normalized
	hasMarks bool // whether there can be marks (see markedRoot) in the results
}

type normalized struct {
	container Value // kept with its id, so that its memory is not reused for another container while the id is in use
	result    Value
}

func (n *normalization) normalize(value Value) (Value, error) {
	id, isContainer := containerIDOf(value)
	if isContainer {
		if done, ok := n.done[id]; ok {
			return done.result, nil
		}
	}

	result, err := n.normalizeValue(value)
	if err != nil {
		return nil, err
	}

	if isContainer {
		n.done[id] = normalized{container: value, result: result}
	}

	return result, nil
}

// withoutMarks returns the given normalized value without the marks in it (see markedRoot)
func (n *normalization) withoutMarks(value Value) Value {
	if object, ok := objectOf(value); ok && n.hasMarks {
		value, _ = n.unmark(object)
	}

	return value
}

func (n *normalization) normalizeValue(value Value) (Value, error) {
	switch v := value.(type) {
	case Object:
		for key, element := range v {
			resolved, err := n.normalize(element)
			if err != nil {
				return nil, err
			}

			if resolved == nil {
				delete(v, key)
			} else {
				v[key] = withoutText(resolved)
			}
		}

		return v, nil
	case Array:
		containsNil := false

		for i, element := range v {
			resolved, err := n.normalize(element)
			if err != nil {
				return nil, err
			}

			if v[i] = n.withoutMarks(withoutText(resolved)); v[i] == nil {
				containsNil = true
			}
		}

		if !containsNil {
			return v, nil
		}

		result := make(Array, 0, len(v))

		for _, element := range v {
			if element != nil {
				result = append(result, element)
			}
		}

		return result, nil
	case concatenation:
		result := make(concatenation, 0, len(v))

		for _, element := range v {
			resolved, err := n.normalize(element)
			if err != nil {
				return nil, err
			}

			if resolved == nil {
				continue
			}

			result = append(result, resolved)
		}

		switch {
		case len(result) == 0:
			return nil, nil
		case len(v) == 1: // the object of a substitution
			return n.withoutMarks(result[0]), nil
		case len(result) == 1:
			return result[0], nil // a literal keeps its text here, for a concatenation that this one is a part of
		case result.containsObject():
			return n.mergeConcatenatedObjects(result)
		case result.containsArray():
			return concatenateArrays(result)
		default:
			return flattenStrings(result), nil
		}
	case *valueWithAlternative: // a mark
		result, err := n.normalize(v.alternative)
		if err != nil {
			return nil, err
		}

		n.hasMarks = true
		object, _ := objectOf(result)

		return &valueWithAlternative{value: null, alternative: object}, nil
	default:
		return value, nil
	}
}

// mergeConcatenatedObjects merges the objects of the given concatenation into a single
// object (for the same keys the values of the later objects override the earlier ones),
// the whitespaces between the concatenated values are ignored, any other value is invalid
func (n *normalization) mergeConcatenatedObjects(concat concatenation) (Value, error) {
	var merged Value

	m := newMerges()

	for _, value := range concat {
		if _, ok := value.(resetKeys); ok || isWhitespaceString(value) {
			continue // the next object has the resets in it
		}

		object, ok := objectOf(value)
		if !ok {
			return nil, invalidConcatenationError()
		}

		if merged == nil {
			merged = value
		} else {
			merged = m.value(merged, object)
		}
	}

	n.hasMarks = n.hasMarks || m.hasMarks

	return merged, nil
}

// concatenateArrays appends the arrays of the given concatenation into a single array,
// the whitespaces between the concatenated values are ignored, any other value is invalid
func concatenateArrays(concat concatenation) (Value, error) {
	result := Array{}

	for _, value := range concat {
		if isWhitespaceString(value) {
			continue
		}

		array, ok := value.(Array)
		if !ok {
			return nil, invalidConcatenationError()
		}

		result = append(result, array...)
	}

	return result, nil
}

func isWhitespaceString(value Value) bool {
	str, ok := value.(String)
	return ok && strings.TrimSpace(string(str)) == ""
}

// flattenStrings joins the parts of the given concatenation into a single String
// value, as the hocon spec defines the result of a string value concatenation to
// be a string; returns the concatenation as it is if any of its parts is not a
// simple value (e.g. an object or an array)
func flattenStrings(concat concatenation) Value {
	var builder strings.Builder

	for _, element := range concat {
		switch element.(type) {
		case String, Int, Float32, Float64, Boolean, Duration, Null, literal:
			builder.WriteString(rawString(element))
		default:
			return concat
		}
	}

	return String(builder.String())
}

func (p *parser) extractObject(isSubObject ...bool) (Object, error) {
	object := Object{}
	parenthesisBalanced := true

	if p.scanner.TokenText() == objectStartToken {
		parenthesisBalanced = false

		p.advance()

		if !parenthesisBalanced && p.scanner.TokenText() == objectEndToken {
			parenthesisBalanced = true

			p.advance()

			return object, nil
		}
	}

	isPath := parenthesisBalanced && len(isSubObject) > 0 && isSubObject[0] // the object of the key before a period
	lastRow := 0

	// the second condition processes the last token before the end of the file, e.g. a trailing key without a value
	for tok := p.scanner.Peek(); tok != scanner.EOF || p.scanner.TokenText() != ""; tok = p.scanner.Peek() {
		if isComment(p.scanner.TokenText(), p.scanner.Peek()) {
			p.consumeComment()
			continue
		}

		if p.scanner.TokenText() == includeToken && !isPath {
			p.advance()

			includedObject, err := p.parseIncludedResource()
			if err != nil {
				return nil, err
			}

			mergeObjects(object, includedObject)
			p.advance()
			p.consumeComments()

			if err := p.skipComma(); err != nil {
				return nil, err
			}

			continue
		}

		if !parenthesisBalanced && p.scanner.TokenText() == objectEndToken {
			parenthesisBalanced = true

			p.advance()

			break
		}

		mode := p.scanner.Mode
		p.scanner.Mode &^= scanner.ScanFloats // a period between digits separates keys too, e.g. in "a.1.5"

		key, err := p.extractKey()
		if err != nil {
			return nil, err
		}

		p.path = append(p.path, key)
		text := p.scanner.TokenText()

		if p.currentRune == scanner.Float { // extractKey returned the key before its period
			text = dotToken
		}

		if text == dotToken && p.keyRest == "" {
			line, column := p.scanner.Line, p.scanner.Column+len(p.scanner.TokenText())-1
			p.advance() // skip "."

			token, peeked := p.scanner.TokenText(), p.scanner.Peek()
			if token == dotToken {
				return nil, adjacentPeriodsError(p.scanner.Line, p.scanner.Column)
			}

			if token == "" || p.scanner.Line != line || isSeparator(token, peeked) || isComment(token, peeked) {
				return nil, trailingPeriodError(line, column)
			}
		}

		if isComment(text, p.scanner.Peek()) { // the separator, or the object, can follow on another line
			p.consumeComments()
			text = p.scanner.TokenText()
		}

		p.scanner.Mode = mode
		isNestedObjectPath := text == dotToken || text == objectStartToken

		if isNestedObjectPath {
			lastRow = p.scanner.Line

			extractedObject, err := p.extractObject(true)
			if err != nil {
				return nil, err
			}

			if existingValue, ok := object[key]; ok {
				object[key] = overrideValue(existingValue, extractedObject)
			} else {
				object[key] = extractedObject
			}
		}

		switch text {
		case equalsToken, colonToken, "+":
			if text == "+" {
				if p.scanner.Peek() != '=' {
					return nil, invalidKeyValueSeparatorError(key, text, p.scanner.Line, p.scanner.Column)
				}

				p.advance() // skip "+", then "=" like the other separators
			}

			p.advance()
			p.consumeComments() // the value starts after the comments, its concatenation is checked on that line
			lastRow = p.scanner.Line

			value, err := p.extractValue()
			if err != nil {
				return nil, err
			}

			// the rest of the line belongs to the value, it is concatenated before the value is combined with an earlier
			// value of the key, so that a self-reference in any part of it refers to that earlier value, e.g. "a = b ${a}"
			value, err = p.concatenateRestOfLine(value)
			if err != nil {
				return nil, err
			}

			value = p.literalOf(value) // the text is kept for the substitutions that refer to the field

			if text == "+" {
				// "a += b" is "a = ${?a} [b]", as the hocon spec defines it, so it appends to the earlier value of the key
				// wherever that comes from: an earlier definition, a fallback config or the file that includes this one
				value = concatenation{p.selfReference(), Array{value}}
			}

			if existingValue, ok := object[key]; ok {
				value = overrideValue(existingValue, value)
			}

			object[key] = value
		default:
			if !isNestedObjectPath { // a key must be followed by a separator or an object
				return nil, invalidKeyValueSeparatorError(key, text, p.scanner.Line, p.scanner.Column)
			}
		}

		for currentRow := p.scanner.Line; currentRow == lastRow && p.scanner.TokenText() != ""; currentRow = p.scanner.Line {
			concatenated, err := p.checkAndConcatenate(object, key)
			if err != nil {
				return nil, err
			}

			if !concatenated {
				break
			}
		}

		p.path = p.path[:len(p.path)-1]

		if isPath {
			return object, nil
		}

		p.consumeComments()

		if p.scanner.Line == lastRow &&
			p.scanner.TokenText() != commaToken &&
			p.scanner.TokenText() != objectEndToken &&
			p.scanner.TokenText() != "" {
			return nil, missingCommaError(p.scanner.Line, p.scanner.Column)
		}

		if err := p.skipComma(); err != nil {
			return nil, err
		}

		if !parenthesisBalanced && p.scanner.TokenText() == objectEndToken {
			parenthesisBalanced = true

			p.advance()

			break
		}
	}

	if !parenthesisBalanced {
		return nil, invalidObjectError("parenthesis do not match", p.scanner.Line, p.scanner.Column)
	}

	return object, nil
}

// skipComma skips the comma after a field or an include, if there is one
func (p *parser) skipComma() error {
	if p.scanner.TokenText() != commaToken {
		return nil
	}

	p.advance()

	if p.scanner.TokenText() == commaToken {
		return adjacentCommasError(p.scanner.Line, p.scanner.Column)
	}

	return nil
}

// extractKey concatenates the parts of a key as in a value, e.g. `a "b.c"` is the key "a b.c"
func (p *parser) extractKey() (string, error) {
	token := p.scanner.TokenText()

	if strings.HasPrefix(token, dotToken) {
		return "", leadingPeriodError(p.scanner.Line, p.scanner.Column)
	}

	if forbiddenCharacters[token] && !isAdjacentKeyRune(p.scanner.Peek()) { // "@a" is accepted
		return "", invalidKeyError(token, p.scanner.Line, p.scanner.Column)
	}

	if p.keyRest != "" {
		token, p.keyRest = p.keyRest, ""
	} else if period := strings.Index(token, dotToken); p.currentRune == scanner.Float && period > 0 {
		p.keyRest = token[period+1:]
		return token[:period], nil
	}

	key, err := p.extractKeyPart(token)
	for err == nil && p.scanner.Line == p.lastLine && p.isKeyPart(p.scanner.TokenText()) {
		whitespaces := p.lastConsumedWhitespaces

		var part string
		part, err = p.extractKeyPart(p.scanner.TokenText())
		key += whitespaces + part
	}

	return key, err
}

func (p *parser) isKeyPart(token string) bool {
	if token == "" || token == dotToken || forbiddenCharacters[token] || isComment(token, p.scanner.Peek()) {
		return false
	}

	return p.currentRune == scanner.String || isUnquotedString(token)
}

func (p *parser) extractKeyPart(token string) (string, error) {
	if isMultiLineString(token, p.scanner.Peek()) {
		text, err := p.extractMultiLineString()
		return string(text), err
	}

	if p.currentRune == scanner.String { // it can have any characters, e.g. "+" or "."
		var err error
		if token, err = p.unquote(token); err != nil {
			return "", err
		}
	}

	p.advance()

	return token, nil
}

func mergeObjects(existing Object, new Object) {
	for key, value := range new {
		if existingValue, ok := existing[key]; ok && existingValue != nil && value != nil {
			value = overrideValue(existingValue, value)
		}
		if value != nil {
			existing[key] = value
		}
	}
}

// overrideValue returns the value of a key that is defined with the existing value and then again with the new one:
//   - a new object is merged into an existing object, and kept as the alternative of an existing value that is not
//     resolved yet (a substitution, a concatenation or a value with alternative), to be merged into it if that
//     resolves to an object
//   - a new object overrides any other existing value, which is kept as null so that the object is not merged into an
//     earlier object of the key later, e.g. the one in the file that includes this one
//   - a new substitution or concatenation keeps the existing value as the fallback for an undefined result, or to be
//     merged into if both resolve to objects
//   - the definitions of a new value with alternative (a key defined more than once) are applied on top of the
//     existing value
//   - any other new value overrides the existing one
func overrideValue(existing, new Value) Value {
	switch v := new.(type) {
	case Object:
		if object, ok := objectOf(existing); ok {
			mergeObjects(object, v)
			return existing
		}

		if !isUnresolved(existing) {
			return &valueWithAlternative{value: null, alternative: v}
		}

		return newValueWithAlternative(existing, v)
	case *Substitution, concatenation:
		return newValueWithAlternative(existing, v)
	case *valueWithAlternative:
		return &valueWithAlternative{value: overrideValue(existing, v.value), alternative: v.alternative, resets: v.resets}
	default:
		return new
	}
}

func newValueWithAlternative(value, alternative Value) *valueWithAlternative {
	return &valueWithAlternative{value: value, alternative: alternative, resets: resetsOf(alternative)}
}

func isUnresolved(value Value) bool {
	switch value.(type) {
	case *Substitution, concatenation, *valueWithAlternative:
		return true
	default:
		return false
	}
}

// resetsOf returns the keys that the given value sets to something other than an object before their object, as null in
// an object, e.g. { c: null } for { c = 1, c { a = 2 } }, or nil if there are none. The object of such a key is not merged
// into an earlier one.
func resetsOf(value Value) Value {
	resets := Object{}
	if addResets(resets, value, map[containerID]bool{}); len(resets) == 0 {
		return nil
	}

	return resets
}

// addResets adds the resets of the given value to the given ones, and reports whether the value itself is reset. It
// checks an object without resets once, as the values can share it (see containerIDOf).
func addResets(resets Object, value Value, withoutResets map[containerID]bool) bool {
	switch v := value.(type) {
	case Object:
		id, _ := containerIDOf(v)
		if withoutResets[id] {
			return false
		}

		for key, element := range v {
			elementResets, ok := resets[key].(Object)
			if !ok {
				elementResets = Object{}
			}

			if resets[key] == Value(null) || addResets(elementResets, element, withoutResets) {
				resets[key] = null
			} else if len(elementResets) > 0 {
				resets[key] = elementResets
			}
		}

		withoutResets[id] = len(resets) == 0
	case concatenation:
		for _, element := range v {
			addResets(resets, element, withoutResets)
		}
	case *valueWithAlternative:
		category := concatenationCategoryOf(v.value)
		if category != concatenatesObjects && category != concatenatesAnything {
			return true
		}

		return addResets(resets, v.value, withoutResets) || addResets(resets, v.alternative, withoutResets)
	}

	return false
}

// resetsAt returns the given resets for the value at the given keys, null if one of the keys is reset
func resetsAt(resets Value, keys []string) Value {
	for _, key := range keys {
		object, ok := resets.(Object)
		if !ok {
			break
		}

		resets = object[key]
	}

	return resets
}

// appendWithResets appends the given value to the given concatenation, after its resets if there are any
func appendWithResets(concat concatenation, value, resets Value) concatenation {
	if keys, ok := resets.(Object); ok {
		concat = append(concat, resetKeys{keys})
	}

	return append(concat, value)
}

// merges has the objects that a merge made, by the ids of the two objects it merged (see containerIDOf), so that the
// same two objects in more than one place of the merged values are merged once
type merges struct {
	done     map[[2]containerID]merge
	hasMarks bool // whether a merge made a mark
}

type merge struct {
	existing, new Object // kept with their ids, so that their memory is not reused for other objects
	merged        Object
}

func newMerges() *merges {
	return &merges{done: map[[2]containerID]merge{}}
}

// object returns the new object merged into the existing one as mergeObjects merges them, but without modifying
// either of them: the existing object is copied, and so is each object of it that an object is merged into, while the
// other values stay shared.
func (m *merges) object(existing, new Object) Object {
	existingID, existingIsContainer := containerIDOf(existing)
	newID, newIsContainer := containerIDOf(new)
	if existingIsContainer && newIsContainer {
		if done, ok := m.done[[2]containerID{existingID, newID}]; ok {
			return done.merged
		}
	}

	merged := make(Object, len(existing)+len(new))
	for key, value := range existing {
		merged[key] = value
	}

	for key, value := range new {
		if existingValue, ok := merged[key]; ok && existingValue != nil && value != nil {
			value = m.value(existingValue, value)
		}

		if value != nil {
			merged[key] = value
		}
	}

	if existingIsContainer && newIsContainer {
		m.done[[2]containerID{existingID, newID}] = merge{existing: existing, new: new, merged: merged}
	}

	return merged
}

// value returns the value of a key that is defined with the existing value and then again with the new one, as
// overrideValue does, but without modifying the existing value
func (m *merges) value(existing, new Value) Value {
	switch v := new.(type) {
	case Object:
		if object, ok := objectOf(existing); ok {
			return marked(m.object(object, v), existing)
		}

		m.hasMarks = true
	case *valueWithAlternative:
		return &valueWithAlternative{value: m.value(existing, v.value), alternative: v.alternative, resets: v.resets}
	}

	return overrideValue(existing, new) // it does not modify the existing value in the other cases
}

// mark returns the given object with the given marks in it. It does not modify the object.
func (m *merges) mark(object, marks Object) Object {
	id, hasMarks := containerIDOf(marks)
	if !hasMarks {
		return object
	}

	objectID, _ := containerIDOf(object)
	if done, ok := m.done[[2]containerID{id, objectID}]; ok {
		return done.merged
	}

	result := shallowCopy(object).(Object)

	for key, mark := range marks {
		if element, ok := object[key].(Object); ok { // the root of a config can be modified, so it can be another value
			elementMarks, _ := objectOf(mark)
			result[key] = marked(m.mark(element, elementMarks), mark)
		}
	}

	m.done[[2]containerID{id, objectID}] = merge{existing: marks, new: object, merged: result}

	return result
}

// unmarking has the results of unmark, by the ids of the objects
type unmarking map[containerID]unmarked

type unmarked struct {
	object        Object // kept with its id, so that its memory is not reused for another object
	result, marks Object
}

// unmark returns the given object without the marks in it, and the marks. It does not modify the object.
func (u unmarking) unmark(object Object) (result, marks Object) {
	id, ok := containerIDOf(object)
	if !ok {
		return object, nil // it is empty
	}

	if done, ok := u[id]; ok {
		return done.result, done.marks
	}

	result = object

	for key, value := range object {
		element, ok := objectOf(value)
		if !ok {
			continue
		}

		element, elementMarks := u.unmark(element)
		if _, isMarked := value.(*valueWithAlternative); !isMarked && elementMarks == nil {
			continue
		}

		if marks == nil {
			result, marks = shallowCopy(object).(Object), Object{}
		}

		result[key], marks[key] = element, marked(elementMarks, value)
	}

	u[id] = unmarked{object: object, result: result, marks: marks}

	return result, marks
}

// selfReference returns the optional substitution of the field whose value is being parsed, e.g. ${?a.b} for the value
// of b in "a { b += 1 }", which refers to the earlier value of the field
func (p *parser) selfReference() *Substitution {
	return substitutionOf(p.path, true)
}

func (p *parser) validateIncludeValue() (*include, error) {
	var required, classpath bool

	token := p.scanner.TokenText()
	if token == "required" {
		required = true

		p.advance()

		if p.scanner.TokenText() != "(" {
			return nil, invalidValueError("missing opening parenthesis", p.scanner.Line, p.scanner.Column)
		}

		p.advance()
		token = p.scanner.TokenText()
	}

	if token == "file" || token == "classpath" {
		classpath = token == "classpath"

		p.advance()

		if p.scanner.TokenText() != "(" {
			return nil, invalidValueError("missing opening parenthesis", p.scanner.Line, p.scanner.Column)
		}

		p.advance()
		path := p.scanner.TokenText()
		p.advance()

		if p.scanner.TokenText() != ")" {
			return nil, invalidValueError("missing closing parenthesis", p.scanner.Line, p.scanner.Column)
		}

		token = path
	}

	if required {
		p.advance()

		if p.scanner.TokenText() != ")" {
			return nil, invalidValueError("missing closing parenthesis", p.scanner.Line, p.scanner.Column)
		}
	}

	tokenLength := len(token)
	if !strings.HasPrefix(token, `"`) || !strings.HasSuffix(token, `"`) || tokenLength < 2 {
		return nil, invalidValueError("expected quoted string, optionally wrapped in 'file(...)' or 'classpath(...)'", p.scanner.Line, p.scanner.Column)
	}

	return &include{path: token[1 : tokenLength-1], classpath: classpath, required: required}, nil // remove double quotes
}

func (p *parser) parseIncludedResource() (Object, error) {
	includeToken, err := p.validateIncludeValue()
	if err != nil {
		return nil, err
	}

	baseDir := path.Dir(p.filepath)
	if includeToken.classpath {
		// the classpath() includes are resolved against the directory of the top-level parsed file
		// (as the go equivalent of the java classpath root) instead of the directory of the including file
		baseDir = p.rootDir
	}

	includePath := includeToken.path
	if includeToken.classpath || !filepath.IsAbs(includePath) {
		// an absolute file path is used as it is, while a classpath() path is always relative to the classpath root
		includePath = path.Join(baseDir, includePath)
	}

	includePaths := []string{includePath}
	if path.Ext(includePath) == "" {
		// an include without a file extension also includes the .json and .conf versions of the file, the values of the .conf version override the .json ones
		includePaths = append(includePaths, includePath+".json", includePath+".conf")
	}

	includedObject := Object{}
	found := false

	var notExistErr error

	for _, includePath := range includePaths {
		includeParser, err := newFileParser(includePath)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) && !isDirectory(includePath) {
				return nil, err
			}

			if notExistErr == nil {
				notExistErr = err
			}

			continue
		}

		object, err := p.parseIncludedFile(includeParser)
		if err != nil {
			return nil, err
		}

		found = true

		mergeObjects(includedObject, object)
	}

	if !found && includeToken.required {
		return nil, notExistErr
	}

	return includedObject, nil
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.IsDir()
}

// parseIncludedFile parses the given file into an Object, inheriting the root directory of the current parser
func (p *parser) parseIncludedFile(includeParser *parser) (includedObject Object, err error) {
	includeParser.includeChain = append(append([]string(nil), p.includeChain...), includeParser.filepath)

	for i, file := range p.includeChain {
		if file == includeParser.filepath {
			cycle := strings.Join(includeParser.includeChain[i:], " -> ")
			return nil, invalidValueError("include cycle: "+cycle, p.scanner.Line, p.scanner.Column)
		}
	}

	includeParser.rootDir = p.rootDir
	// the included object is the value of the object being parsed, at its path
	includeParser.includePrefix = append([]string(nil), p.path...)
	includeParser.path = append([]string(nil), p.path...)
	includeParser.advance()
	includeParser.consumeComments()

	if includeParser.scanner.TokenText() == arrayStartToken {
		err = invalidValueError("included file cannot contain an array as the root value", includeParser.scanner.Line, includeParser.scanner.Column)
	} else {
		includedObject, err = includeParser.extractRootObject()
	}

	var parseErr *ParseError
	if errors.As(err, &parseErr) && parseErr.file == "" { // otherwise it is in a file that this one includes
		parseErr.file = includeParser.filepath
	}

	return includedObject, err
}

func (p *parser) checkAndConcatenate(object Object, key string) (bool, error) {
	if lastValue, ok := object[key]; ok && p.canConcatenate(lastValue, p.scanner.TokenText(), p.scanner.Peek()) {
		lastConsumedWhitespaces := p.lastConsumedWhitespaces

		value, err := p.extractValue()
		if err != nil {
			return false, err
		}

		value = p.concatenated(value)

		if withAlternative, ok := lastValue.(*valueWithAlternative); ok {
			// the key is defined again on this line, the rest of the line belongs to the new value
			withAlternative.alternative = concatenate(withAlternative.alternative, lastConsumedWhitespaces, value)
			withAlternative.resets = resetsOf(withAlternative.alternative)
		} else {
			object[key] = concatenate(lastValue, lastConsumedWhitespaces, value)
		}

		return true, nil
	}

	return false, nil
}

func (p *parser) checkConcatenation(lastValue Value) (Value, error) {
	if p.canConcatenate(lastValue, p.scanner.TokenText(), p.scanner.Peek()) {
		lastValue = p.concatenated(lastValue) // before the next value is extracted, which can be a duration too
		lastConsumedWhitespaces := p.lastConsumedWhitespaces

		value, err := p.extractValue()
		if err != nil {
			return nil, err
		}

		return concatenate(lastValue, lastConsumedWhitespaces, p.concatenated(value)), nil
	}

	return nil, nil
}

// concatenateRestOfLine concatenates the given value with the values that follow it on the line on which it ends
func (p *parser) concatenateRestOfLine(value Value) (Value, error) {
	for p.scanner.Line == p.lastLine && p.currentRune != ',' && p.currentRune != ']' && p.currentRune != '}' {
		concatenated, err := p.checkConcatenation(value)
		if err != nil {
			return nil, err
		}

		if concatenated == nil {
			break
		}

		value = concatenated
	}

	return value, nil
}

// withText keeps the text of the given value, a number, boolean or duration that has just been extracted (see literalOf)
func (p *parser) withText(value Value, text string) Value {
	p.lastText = text
	return value
}

// literalOf returns the given value, which has just been extracted, with its text if it is a number, boolean or duration
// that is written differently from what its String method returns, and any other value as it is
func (p *parser) literalOf(value Value) Value {
	switch value.(type) {
	case Int, Float64, Boolean, Duration:
		if p.lastText != value.String() {
			return literal{Value: value, text: p.lastText}
		}
	}

	return value
}

// concatenated returns the given value, which has just been extracted, as a part of a concatenation, which uses the text
// of the value as it is written: "a = 1.10 x", "a = on x" and "a = 1m x" are "1.10 x", "on x" and "1m x", while the
// values themselves are 1.1, true and 1m0s. A duration is a string there even if the other parts are undefined, e.g.
// "60s" in "a = 60s${?x}", which would be "1m" as a duration.
func (p *parser) concatenated(value Value) Value {
	if _, ok := value.(Duration); ok {
		return String(p.lastText)
	}

	return p.literalOf(value)
}

// concatenate appends the given value, with the whitespaces before it, to the last value or to its concatenation. An
// object that follows an object is merged into it instead, as the Lightbend config library does while parsing, so that
// a substitution in it refers to the values of the earlier object as the earlier values of its key, e.g. ${a.b} in
// "a = { b = 1 } { b = ${a.b} 2 }" refers to the 1
func concatenate(lastValue Value, whitespaces string, value Value) Value {
	lastConcatenation, isConcatenation := lastValue.(concatenation)

	last := lastValue
	if isConcatenation {
		last = lastConcatenation[len(lastConcatenation)-1]
	}

	object, isObject := value.(Object)
	if lastObject, ok := last.(Object); ok && isObject {
		mergeObjects(lastObject, object)

		if isConcatenation { // the merged object is appended again, with its resets
			return appendWithResets(lastConcatenation[:len(lastConcatenation)-1], lastObject, resetsOf(lastObject))
		}

		return lastValue
	}

	if !isConcatenation {
		lastConcatenation = concatenation{lastValue}
	}

	// adjacent values have nothing between them, so an empty string in a concatenation is always a value, which
	// makes it defined even if its other parts are undefined optional substitutions, e.g. b in "b = ""${?x}" is ""
	if whitespaces != "" {
		lastConcatenation = append(lastConcatenation, String(whitespaces))
	}

	if isObject {
		return appendWithResets(lastConcatenation, object, resetsOf(object))
	}

	return append(lastConcatenation, value)
}

func (p *parser) extractArray() (Array, error) {
	if firstToken := p.scanner.TokenText(); firstToken != arrayStartToken {
		return nil, invalidArrayError(fmt.Sprintf("%q is not an array start token", firstToken), p.scanner.Line, p.scanner.Column)
	}

	p.advance()
	p.consumeComments()

	token := p.scanner.TokenText()
	if token == commaToken {
		return nil, leadingCommaError(p.scanner.Line, p.scanner.Column)
	}

	var array Array

	if token == arrayEndToken { // empty array
		p.advance()
		return array, nil
	}

	parenthesisBalanced := false
	lastRow := 0

	for tok := p.scanner.Peek(); tok != scanner.EOF; tok = p.scanner.Peek() {
		lastRow = p.scanner.Line

		value, err := p.extractValue()
		if err != nil {
			return nil, err
		}

		value, err = p.concatenateRestOfLine(value)
		if err != nil {
			return nil, err
		}

		array = append(array, value)

		p.consumeComments()
		token = p.scanner.TokenText()

		// at the end of the input the array is reported as not closed below
		if p.scanner.Line == lastRow && token != commaToken && token != arrayEndToken && p.currentRune != scanner.EOF {
			return nil, missingCommaError(p.scanner.Line, p.scanner.Column)
		}

		if p.scanner.TokenText() == commaToken {
			p.advance() // skip comma

			p.consumeComments()
			token = p.scanner.TokenText()

			if token == commaToken {
				return nil, adjacentCommasError(p.scanner.Line, p.scanner.Column)
			}
		}

		if !parenthesisBalanced && token == arrayEndToken {
			parenthesisBalanced = true

			p.advance()

			break
		}
	}

	if !parenthesisBalanced {
		return nil, invalidArrayError("parenthesis do not match", p.scanner.Line, p.scanner.Column)
	}

	return array, nil
}

func (p *parser) extractValue() (Value, error) {
	p.consumeComments()
	token := p.scanner.TokenText()
	if token == "-" && p.scanner.Peek() >= '0' && p.scanner.Peek() <= '9' {
		p.advance()
		token += p.scanner.TokenText()
	}

	// the scanner also accepts Go numbers like "0x10" or "1_000", they are not numbers
	// in HOCON but unquoted strings, which can start with a number that has a '+' in its exponent, e.g. "1e+06_steps"
	isNumber := p.currentRune == scanner.Int || p.currentRune == scanner.Float
	if textStart := strings.IndexAny(token, "_xXoObB"); isNumber && textStart >= 0 {
		token = p.glueAdjacent(token)
		if strings.HasSuffix(token[:textStart], "+") || !isUnquotedString(token[textStart:]) {
			return nil, invalidValueError(fmt.Sprintf("unknown value: %q", token), p.scanner.Line, p.scanner.Column)
		}
		p.advance()
		return String(token), nil
	}

	switch p.currentRune {
	case scanner.EOF:
		return nil, invalidValueError("expected a value, got: end of file", p.scanner.Line, p.scanner.Column)
	case scanner.Int:
		if glued := p.glueAdjacent(token); glued != token {
			if strings.HasPrefix(token, "-") && !isUnquotedString(glued[len(token):]) {
				return nil, invalidValueError(fmt.Sprintf("unknown value: %q", glued), p.scanner.Line, p.scanner.Column)
			}
			p.advance()
			return p.withText(numberLedValue(glued), glued), nil
		}

		value, err := strconv.Atoi(token)
		if err != nil {
			// the integer is too large
			p.advance()
			return String(token), nil
		}

		if p.extractDurationUnit() != 0 {
			text := token + p.lastConsumedWhitespaces + p.scanner.TokenText()
			p.advance()
			return p.withText(durationOf(text), text), nil
		}

		return p.withText(Int(value), token), nil
	case scanner.Float:
		if glued := p.glueAdjacent(token); glued != token {
			if strings.HasPrefix(token, "-") && !isUnquotedString(glued[len(token):]) {
				return nil, invalidValueError(fmt.Sprintf("unknown value: %q", glued), p.scanner.Line, p.scanner.Column)
			}
			p.advance()
			return p.withText(numberLedValue(glued), glued), nil
		}

		value, err := strconv.ParseFloat(token, 64)
		if err != nil {
			if isUnquotedString(token) {
				p.advance()
				return String(token), nil
			} else {
				return nil, err
			}
		}

		if p.extractDurationUnit() != 0 {
			text := token + p.lastConsumedWhitespaces + p.scanner.TokenText()
			p.advance()
			return p.withText(durationOf(text), text), nil
		}

		return p.withText(Float64(value), token), nil
	case scanner.String:
		if isMultiLineString(token, p.scanner.Peek()) {
			return p.extractMultiLineString()
		}

		unquoted, err := p.unquote(token)
		if err != nil {
			return nil, err
		}

		p.advance()

		return String(unquoted), nil
	case scanner.Ident:
		token = p.glueAdjacent(token)

		switch {
		case token == string(null):
			p.advance()
			return null, nil
		case isBooleanString(token):
			p.advance()
			return p.withText(newBooleanFromString(token), token), nil
		case isUnquotedString(token):
			p.advance()
			return String(token), nil
		}
	default:
		switch {
		case token == objectStartToken:
			return p.extractObject()
		case token == arrayStartToken:
			return p.extractArray()
		case isSubstitution(token, p.scanner.Peek()):
			return p.extractSubstitution()
		case isUnquotedString(token):
			if token == "-" {
				token = p.glueAdjacent(token)
				if !isUnquotedString(token) {
					return nil, invalidValueError(fmt.Sprintf("unknown value: %q", token), p.scanner.Line, p.scanner.Column)
				}
			}
			p.advance()
			return String(token), nil
		}
	}

	return nil, invalidValueError(fmt.Sprintf("unknown value: %q", token), p.scanner.Line, p.scanner.Column)
}

func (p *parser) extractDurationUnit() time.Duration {
	p.advance()

	if p.scanner.Line == p.lastLine {
		return durationUnitOf(p.scanner.TokenText())
	}

	return time.Duration(0)
}

func durationUnitOf(text string) time.Duration {
	switch text {
	case "ns", "nano", "nanos", "nanosecond", "nanoseconds":
		return time.Nanosecond
	case "us", "micro", "micros", "microsecond", "microseconds":
		return time.Microsecond
	case "ms", "milli", "millis", "millisecond", "milliseconds":
		return time.Millisecond
	case "s", "second", "seconds":
		return time.Second
	case "m", "minute", "minutes":
		return time.Minute
	case "h", "hour", "hours":
		return time.Hour
	case "d", "day", "days":
		return time.Hour * 24
	}

	return time.Duration(0)
}

// glueAdjacent glues the tokens that immediately follow the given token (without
// any whitespace in between) into a single unquoted string run, as the scanner
// splits values like "2.2.0" or "bar10.0" into multiple tokens
func (p *parser) glueAdjacent(token string) string {
	if !isAdjacentValueRune(p.scanner.Peek()) {
		return token
	}

	var builder strings.Builder

	builder.WriteString(token)

	for isAdjacentValueRune(p.scanner.Peek()) {
		p.advance()
		builder.WriteString(p.scanner.TokenText())
	}

	return builder.String()
}

// numberLedValue converts the given unquoted string run that starts with a number
// into an Int, Float64 or Duration if the whole text forms one, otherwise returns
// it as a String (e.g. version numbers like "2.2.0" or "1.2.3-SNAPSHOT")
func numberLedValue(text string) Value {
	if value, err := strconv.Atoi(text); err == nil {
		return Int(value)
	}

	if value, err := strconv.ParseFloat(text, 64); err == nil {
		return Float64(value)
	}

	return durationOf(text)
}

// durationOf returns the text as a Duration
func durationOf(text string) Value {
	if duration, ok := durationFromString(text); ok {
		return Duration(duration)
	}

	return String(text)
}

func splitDuration(text string) (string, time.Duration) {
	unitStart := len(text)
	for unitStart > 0 && unicode.IsLetter(rune(text[unitStart-1])) {
		unitStart--
	}

	if unitStart == len(text) {
		return text, time.Millisecond
	}

	return text[:unitStart], durationUnitOf(text[unitStart:])
}

func isAdjacentValueRune(ch rune) bool {
	return ch == '.' || isAdjacentKeyRune(ch)
}

func isAdjacentKeyRune(ch rune) bool {
	return ch == '-' || ch == '_' || unicode.IsLetter(ch) || unicode.IsDigit(ch)
}

func (p *parser) extractSubstitution() (*Substitution, error) {
	p.advance() // skip "$"
	p.advance() // skip "{"

	optional := false
	if p.scanner.TokenText() == "?" {
		optional = true

		p.advance()
	}

	token := p.scanner.TokenText()
	mode := p.scanner.Mode
	if token == "-" {
		// Plus signs in exponents are not valid in unquoted paths.
		p.scanner.Mode &^= scanner.ScanFloats
		defer func() { p.scanner.Mode = mode }()
	}
	if token == objectEndToken {
		return nil, invalidSubstitutionError("path expression cannot be empty", p.scanner.Line, p.scanner.Column)
	}

	if token == dotToken {
		return nil, leadingPeriodError(p.scanner.Line, p.scanner.Column)
	}

	var pathBuilder strings.Builder

	var keys []string       // the keys of the path, kept if a part of it is quoted (see Substitution)
	var key strings.Builder // the key that is being read
	quoted := false

	parenthesisBalanced := false

	var previousToken string

	for tok := p.scanner.Peek(); tok != scanner.EOF; tok = p.scanner.Peek() {
		if isComment(token, p.scanner.Peek()) {
			return nil, invalidSubstitutionError("comments are not allowed inside substitutions", p.scanner.Line, p.scanner.Column)
		}

		if p.currentRune == scanner.String {
			unquoted, err := p.unquote(token)
			if err != nil {
				return nil, err
			}

			key.WriteString(unquoted) // the periods of a quoted part do not separate keys
			quoted = true
		} else {
			for i, part := range strings.Split(token, dotToken) {
				if i > 0 {
					keys = append(keys, key.String())
					key.Reset()
				}

				key.WriteString(part)
			}
		}

		pathBuilder.WriteString(token)
		p.advance()
		token = p.scanner.TokenText()

		if previousToken == dotToken && token == dotToken {
			return nil, adjacentPeriodsError(p.scanner.Line, p.scanner.Column)
		}

		if token == objectEndToken {
			if previousToken == dotToken {
				return nil, trailingPeriodError(p.scanner.Line, p.scanner.Column-1)
			}

			parenthesisBalanced = true

			p.scanner.Mode = mode
			p.advance()

			break
		}

		if forbiddenCharacters[token] {
			return nil, invalidKeyError(token, p.scanner.Line, p.scanner.Column)
		}

		if previousToken != dotToken && !strings.HasPrefix(token, dotToken) { // the whitespaces inside a key belong to it
			key.WriteString(p.lastConsumedWhitespaces)
			pathBuilder.WriteString(p.lastConsumedWhitespaces)
		}

		previousToken = token
	}

	if !parenthesisBalanced {
		return nil, invalidSubstitutionError("missing closing parenthesis", p.scanner.Line, p.scanner.Column)
	}

	substitution := &Substitution{path: pathBuilder.String(), optional: optional}
	if quoted {
		substitution.keys = append(keys, key.String())
	}

	if len(p.includePrefix) == 0 {
		return substitution, nil
	}

	// a file included in an object refers to that object first, so the path of the object prefixes the path
	prefixed := substitutionOf(append(append([]string(nil), p.includePrefix...), substitution.pathKeys()...), optional)
	prefixed.prefix = len(p.includePrefix)

	return prefixed, nil
}

// consumeComment skips the characters of the comment, not its tokens, as a token can reach into the next line
func (p *parser) consumeComment() {
	for next := p.scanner.Peek(); next != '\n' && next != scanner.EOF; next = p.scanner.Peek() {
		p.scanner.Next()
	}
	p.advance()
}

// consumeComments skips the consecutive comments, as each comment ends at the end of its line
func (p *parser) consumeComments() {
	for isComment(p.scanner.TokenText(), p.scanner.Peek()) {
		p.consumeComment()
	}
}

// unquote decodes the quoted string token by the JSON string rules, as the HOCON spec defines quoted strings
func (p *parser) unquote(token string) (string, error) {
	var unquoted string
	if err := json.Unmarshal([]byte(token), &unquoted); err != nil {
		return "", invalidQuotedStringError(token, p.scanner.Line, p.scanner.Column)
	}

	return unquoted, nil
}

func (p *parser) extractMultiLineString() (String, error) {
	line, column := p.scanner.Line, p.scanner.Column // Next invalidates them
	p.scanner.Next()

	adjacentQuoteCount := 0

	var multiLineBuilder strings.Builder

	for next := p.scanner.Next(); next != scanner.EOF; next = p.scanner.Next() {
		multiLineBuilder.WriteRune(next)

		if next == '"' {
			adjacentQuoteCount++
		} else {
			adjacentQuoteCount = 0
		}

		if adjacentQuoteCount >= 3 && p.scanner.Peek() != '"' {
			break
		}
	}

	if adjacentQuoteCount >= 3 {
		p.advance()

		return String(multiLineBuilder.String()[:multiLineBuilder.Len()-3]), nil
	}

	return "", unclosedMultiLineStringError(line, column)
}

func (p *parser) isTokenConcatenable(currentText string, peeked rune) bool {
	return currentText != "" && // the empty token at the end of the input would otherwise pass as an unquoted string
		!isComment(currentText, peeked) &&
		(isSubstitution(currentText, peeked) || isUnquotedString(currentText) || p.currentRune == scanner.String)
}

type concatenationCategory int

const (
	concatenatesNothing concatenationCategory = iota
	concatenatesSimpleValues
	concatenatesObjects
	concatenatesArrays
	concatenatesAnything
)

// concatenationCategoryOf returns the kind of values the given value can be concatenated
// with, as the hocon spec defines: objects concatenate with objects, arrays with arrays and
// simple values with simple values; substitutions concatenate with anything, as their type
// is only known after the resolution
func concatenationCategoryOf(value Value) concatenationCategory {
	switch v := value.(type) {
	case Object:
		return concatenatesObjects
	case Array:
		return concatenatesArrays
	case *Substitution:
		return concatenatesAnything
	case *valueWithAlternative:
		return concatenationCategoryOf(v.alternative) // the rest of the line is concatenated to the new value
	case concatenation:
		category := concatenatesAnything

		for _, element := range v {
			switch element := element.(type) {
			case Object:
				return concatenatesObjects
			case Array:
				return concatenatesArrays
			case *Substitution:
			case String:
				if strings.TrimSpace(string(element)) != "" { // ignore the whitespaces between the concatenated values
					category = concatenatesSimpleValues
				}
			default:
				category = concatenatesSimpleValues
			}
		}

		return category
	default:
		if value.isConcatenable() {
			return concatenatesSimpleValues
		}

		return concatenatesNothing
	}
}

// canConcatenate reports whether the given value can be concatenated with the value
// that starts at the current token
func (p *parser) canConcatenate(lastValue Value, token string, peeked rune) bool {
	switch concatenationCategoryOf(lastValue) {
	case concatenatesObjects:
		return token == objectStartToken || isSubstitution(token, peeked)
	case concatenatesArrays:
		return token == arrayStartToken || isSubstitution(token, peeked)
	case concatenatesSimpleValues:
		return p.isTokenConcatenable(token, peeked)
	case concatenatesAnything:
		return token == objectStartToken || token == arrayStartToken || p.isTokenConcatenable(token, peeked)
	default:
		return false
	}
}

func isBooleanString(token string) bool {
	return token == "true" || token == "yes" || token == "on" || token == "false" || token == "no" || token == "off"
}

func isSubstitution(token string, peekedToken rune) bool {
	return token == "$" && peekedToken == '{'
}

func isComment(token string, peekedToken rune) bool {
	return token == commentToken || (token == "/" && peekedToken == '/')
}

func isSeparator(token string, peekedToken rune) bool {
	return token == equalsToken || token == colonToken || (token == "+" && peekedToken == '=')
}

func isUnquotedString(token string) bool {
	for forbiddenChar := range forbiddenCharacters {
		if strings.Contains(token, forbiddenChar) {
			return false
		}
	}

	return true
}

func isMultiLineString(token string, peekedToken rune) bool {
	return token == `""` && peekedToken == '"'
}

type include struct {
	path      string
	classpath bool
	required  bool
}
