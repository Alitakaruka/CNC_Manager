package klipper

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// Params is a map of named command or response parameters.
type Params map[string]any

// ParamType identifies the wire encoding of a Klipper message parameter.
type ParamType int

const (
	ParamUint32 ParamType = iota // %u
	ParamInt32                   // %i
	ParamUint16                  // %hu
	ParamInt16                   // %hi
	ParamUint8                   // %c
	ParamBytes                   // %*s, %.*s, %s
)

// ParamSpec describes a single parameter in a Klipper command or response format string.
type ParamSpec struct {
	Name   string
	Format string
	Type   ParamType
}

// MessageSpec describes a command or response defined in the MCU dictionary.
type MessageSpec struct {
	ID     int32
	Name   string
	Format string
	Params []ParamSpec
}

// Message is a decoded Klipper message (response or command).
type Message struct {
	ID     int32
	Name   string
	Params Params
}

// Uint32 returns a uint32 parameter value (or 0 if missing/mismatched).
func (m Message) Uint32(key string) uint32 {
	v, ok := m.Params[key]
	if !ok {
		return 0
	}
	switch x := v.(type) {
	case uint32:
		return x
	case int32:
		return uint32(x)
	case uint16:
		return uint32(x)
	case uint8:
		return uint32(x)
	case int:
		return uint32(x)
	case int64:
		return uint32(x)
	case uint64:
		return uint32(x)
	default:
		return 0
	}
}

// Int32 returns an int32 parameter value (or 0 if missing/mismatched).
func (m Message) Int32(key string) int32 {
	v, ok := m.Params[key]
	if !ok {
		return 0
	}
	switch x := v.(type) {
	case int32:
		return x
	case uint32:
		return int32(x)
	case int16:
		return int32(x)
	case uint16:
		return int32(x)
	case uint8:
		return int32(x)
	case int:
		return int32(x)
	case int64:
		return int32(x)
	default:
		return 0
	}
}

// Uint16 returns a uint16 parameter value.
func (m Message) Uint16(key string) uint16 {
	return uint16(m.Uint32(key))
}

// Int16 returns an int16 parameter value.
func (m Message) Int16(key string) int16 {
	return int16(m.Int32(key))
}

// Uint8 returns a uint8 parameter value.
func (m Message) Uint8(key string) uint8 {
	return uint8(m.Uint32(key))
}

// Bool returns true if the integer parameter is non-zero.
func (m Message) Bool(key string) bool {
	return m.Uint32(key) != 0
}

// Bytes returns a byte-slice parameter value.
func (m Message) Bytes(key string) []byte {
	v, ok := m.Params[key]
	if !ok {
		return nil
	}
	switch x := v.(type) {
	case []byte:
		return x
	case string:
		return []byte(x)
	default:
		return nil
	}
}

// String returns a string representation of a byte-slice or string parameter.
func (m Message) String(key string) string {
	return string(m.Bytes(key))
}

// OID returns the "oid" parameter and whether the message contains one.
func (m Message) OID() (uint8, bool) {
	if _, ok := m.Params["oid"]; !ok {
		return 0, false
	}
	return m.Uint8("oid"), true
}

// Enumeration stores bidirectional mappings between symbolic names and integer IDs.
type Enumeration struct {
	Name        string
	NameToValue map[string]int32
	ValueToName map[int32]string
}

// Value looks up the numeric value for a symbolic name.
func (e *Enumeration) Value(name string) (int32, bool) {
	if e == nil {
		return 0, false
	}
	v, ok := e.NameToValue[name]
	return v, ok
}

// Label looks up the symbolic name for a numeric value.
func (e *Enumeration) Label(val int32) (string, bool) {
	if e == nil {
		return "", false
	}
	s, ok := e.ValueToName[val]
	return s, ok
}

// Names returns all symbolic names in sorted order.
func (e *Enumeration) Names() []string {
	if e == nil {
		return nil
	}
	out := make([]string, 0, len(e.NameToValue))
	for k := range e.NameToValue {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// MCUInfo summarizes MCU identity, capabilities, and hardware constants parsed from the dictionary.
type MCUInfo struct {
	MCU             string
	Version         string
	BuildVersions   string
	ClockFreq       uint64
	ADCMax          uint16
	PWMMax          uint16
	StatsSumSQBase  uint32
	StepperBothEdge bool
	ReservedPins    map[string][]string
	BusPins         map[string][]string
	Config          map[string]any
}

// PinSpec represents a parsed Klipper pin specification such as "^!PA5".
type PinSpec struct {
	Name     string
	Invert   bool
	PullUp   bool
	PullDown bool
}

// ParsePinSpec parses Klipper pin modifiers ('^' pull-up, '~' pull-down, '!' invert)
// from a pin specification string such as "^!PA5" or "PB12".
func ParsePinSpec(spec string) PinSpec {
	s := strings.TrimSpace(spec)
	var p PinSpec
	for len(s) > 0 {
		switch s[0] {
		case '!':
			p.Invert = !p.Invert
			s = s[1:]
		case '^':
			p.PullUp = true
			s = s[1:]
		case '~':
			p.PullDown = true
			s = s[1:]
		default:
			p.Name = s
			return p
		}
	}
	p.Name = s
	return p
}

// Dictionary holds the complete parsed Klipper MCU data dictionary.
type Dictionary struct {
	RawJSON       []byte
	Version       string
	BuildVersions string
	Config        map[string]any
	Info          MCUInfo

	commandsByName  map[string]*MessageSpec
	commandsByID    map[int32]*MessageSpec
	responsesByName map[string]*MessageSpec
	responsesByID   map[int32]*MessageSpec
	enumerations    map[string]*Enumeration
}

type rawDictionary struct {
	Version       string                                `json:"version"`
	BuildVersions string                                `json:"build_versions"`
	Config        map[string]any                        `json:"config"`
	Commands      map[string]int32                      `json:"commands"`
	Responses     map[string]int32                      `json:"responses"`
	Output        map[string]int32                      `json:"output"`
	Enumerations  map[string]map[string]json.RawMessage `json:"enumerations"`
}

// BootstrapDictionary creates a minimal dictionary containing only the fixed
// protocol messages ("identify" = 1 and "identify_response" = 0) used before
// the full MCU dictionary is downloaded.
func BootstrapDictionary() *Dictionary {
	d := &Dictionary{
		Config:          make(map[string]any),
		commandsByName:  make(map[string]*MessageSpec),
		commandsByID:    make(map[int32]*MessageSpec),
		responsesByName: make(map[string]*MessageSpec),
		responsesByID:   make(map[int32]*MessageSpec),
		enumerations:    make(map[string]*Enumeration),
	}
	cmdSpec, _ := parseMessageSpec(CmdIdentifyID, "identify offset=%u count=%c")
	respSpec, _ := parseMessageSpec(RespIdentifyID, "identify_response offset=%u data=%.*s")
	d.commandsByName[cmdSpec.Name] = cmdSpec
	d.commandsByID[cmdSpec.ID] = cmdSpec
	d.responsesByName[respSpec.Name] = respSpec
	d.responsesByID[respSpec.ID] = respSpec
	return d
}

// ParseDictionary parses a decompressed Klipper MCU dictionary JSON document.
func ParseDictionary(rawJSON []byte) (*Dictionary, error) {
	var raw rawDictionary
	if err := json.Unmarshal(rawJSON, &raw); err != nil {
		return nil, fmt.Errorf("klipper: parse dictionary JSON: %w", err)
	}

	d := &Dictionary{
		RawJSON:         append([]byte(nil), rawJSON...),
		Version:         raw.Version,
		BuildVersions:   raw.BuildVersions,
		Config:          raw.Config,
		commandsByName:  make(map[string]*MessageSpec, len(raw.Commands)),
		commandsByID:    make(map[int32]*MessageSpec, len(raw.Commands)),
		responsesByName: make(map[string]*MessageSpec, len(raw.Responses)),
		responsesByID:   make(map[int32]*MessageSpec, len(raw.Responses)),
		enumerations:    make(map[string]*Enumeration, len(raw.Enumerations)),
	}
	if d.Config == nil {
		d.Config = make(map[string]any)
	}

	for format, id := range raw.Commands {
		spec, err := parseMessageSpec(id, format)
		if err != nil {
			return nil, fmt.Errorf("klipper: parse command %q: %w", format, err)
		}
		d.commandsByName[spec.Name] = spec
		d.commandsByID[spec.ID] = spec
	}
	for format, id := range raw.Responses {
		spec, err := parseMessageSpec(id, format)
		if err != nil {
			return nil, fmt.Errorf("klipper: parse response %q: %w", format, err)
		}
		d.responsesByName[spec.Name] = spec
		d.responsesByID[spec.ID] = spec
	}
	for format, id := range raw.Output {
		spec := parseOutputSpec(id, format)
		d.responsesByID[spec.ID] = spec
	}
	// Ensure fixed identify entries always exist even in minimal/test dictionaries.
	if _, ok := d.commandsByID[CmdIdentifyID]; !ok {
		spec, _ := parseMessageSpec(CmdIdentifyID, "identify offset=%u count=%c")
		d.commandsByName[spec.Name] = spec
		d.commandsByID[spec.ID] = spec
	}
	if _, ok := d.responsesByID[RespIdentifyID]; !ok {
		spec, _ := parseMessageSpec(RespIdentifyID, "identify_response offset=%u data=%.*s")
		d.responsesByName[spec.Name] = spec
		d.responsesByID[spec.ID] = spec
	}

	for enumName, entries := range raw.Enumerations {
		enum, err := parseEnumeration(enumName, entries)
		if err != nil {
			return nil, fmt.Errorf("klipper: parse enumeration %q: %w", enumName, err)
		}
		d.enumerations[enumName] = enum
	}

	d.Info = buildMCUInfo(d)
	return d, nil
}

func buildMCUInfo(d *Dictionary) MCUInfo {
	info := MCUInfo{
		Version:       d.Version,
		BuildVersions: d.BuildVersions,
		ReservedPins:  make(map[string][]string),
		BusPins:       make(map[string][]string),
		Config:        make(map[string]any, len(d.Config)),
	}
	for k, v := range d.Config {
		info.Config[k] = v
		switch {
		case k == "MCU":
			if s, ok := v.(string); ok {
				info.MCU = s
			}
		case k == "CLOCK_FREQ":
			info.ClockFreq = configUint64(v)
		case k == "ADC_MAX":
			info.ADCMax = uint16(configUint64(v))
		case k == "PWM_MAX":
			info.PWMMax = uint16(configUint64(v))
		case k == "STATS_SUMSQ_BASE":
			info.StatsSumSQBase = uint32(configUint64(v))
		case k == "STEPPER_BOTH_EDGE":
			info.StepperBothEdge = configUint64(v) != 0
		case strings.HasPrefix(k, "RESERVE_PINS_"):
			name := strings.TrimPrefix(k, "RESERVE_PINS_")
			if s, ok := v.(string); ok && s != "" {
				info.ReservedPins[name] = splitCSV(s)
			}
		case strings.HasPrefix(k, "BUS_PINS_"):
			name := strings.TrimPrefix(k, "BUS_PINS_")
			if s, ok := v.(string); ok && s != "" {
				info.BusPins[name] = splitCSV(s)
			}
		}
	}
	return info
}

func configUint64(v any) uint64 {
	switch x := v.(type) {
	case float64:
		if x < 0 {
			return 0
		}
		return uint64(x)
	case int:
		return uint64(x)
	case int64:
		return uint64(x)
	case uint64:
		return x
	case string:
		u, _ := strconv.ParseUint(strings.TrimSpace(x), 10, 64)
		return u
	default:
		return 0
	}
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseEnumeration(enumName string, entries map[string]json.RawMessage) (*Enumeration, error) {
	e := &Enumeration{
		Name:        enumName,
		NameToValue: make(map[string]int32, len(entries)),
		ValueToName: make(map[int32]string, len(entries)),
	}
	for k, rawVal := range entries {
		var single int32
		if err := json.Unmarshal(rawVal, &single); err == nil {
			e.NameToValue[k] = single
			e.ValueToName[single] = k
			continue
		}
		var pair [2]int32
		if err := json.Unmarshal(rawVal, &pair); err == nil {
			startVal, count := pair[0], pair[1]
			prefix, base, ok := splitTrailingDigits(k)
			if !ok {
				return nil, fmt.Errorf("range key %q has no numeric suffix", k)
			}
			for i := int32(0); i < count; i++ {
				name := fmt.Sprintf("%s%d", prefix, base+int(i))
				val := startVal + i
				e.NameToValue[name] = val
				e.ValueToName[val] = name
			}
			continue
		}
		return nil, fmt.Errorf("unsupported enumeration entry %q: %s", k, string(rawVal))
	}
	return e, nil
}

func splitTrailingDigits(s string) (prefix string, num int, ok bool) {
	i := len(s)
	for i > 0 && s[i-1] >= '0' && s[i-1] <= '9' {
		i--
	}
	if i == len(s) {
		return "", 0, false
	}
	n, err := strconv.Atoi(s[i:])
	if err != nil {
		return "", 0, false
	}
	return s[:i], n, true
}

func parseMessageSpec(id int32, format string) (*MessageSpec, error) {
	fields := strings.Fields(format)
	if len(fields) == 0 {
		return nil, fmt.Errorf("empty format string")
	}
	spec := &MessageSpec{
		ID:     id,
		Name:   fields[0],
		Format: format,
		Params: make([]ParamSpec, 0, len(fields)-1),
	}
	for _, tok := range fields[1:] {
		eq := strings.IndexByte(tok, '=')
		if eq <= 0 || eq == len(tok)-1 {
			return nil, fmt.Errorf("invalid parameter token %q", tok)
		}
		pName := tok[:eq]
		pFmt := tok[eq+1:]
		pType, err := parseParamType(pFmt)
		if err != nil {
			return nil, fmt.Errorf("parameter %q: %w", pName, err)
		}
		spec.Params = append(spec.Params, ParamSpec{
			Name:   pName,
			Format: pFmt,
			Type:   pType,
		})
	}
	return spec, nil
}

func parseOutputSpec(id int32, format string) *MessageSpec {
	spec := &MessageSpec{
		ID:     id,
		Name:   "#output",
		Format: format,
	}
	argIdx := 0
	for i := 0; i < len(format); i++ {
		if format[i] != '%' || i+1 >= len(format) {
			continue
		}
		if format[i+1] == '%' {
			i++
			continue
		}
		// Match known Klipper printf tokens: %.*s, %*s, %hu, %hi, %u, %i, %c, %s
		rem := format[i:]
		var tok string
		switch {
		case strings.HasPrefix(rem, "%.*s"):
			tok = "%.*s"
		case strings.HasPrefix(rem, "%*s"):
			tok = "%*s"
		case strings.HasPrefix(rem, "%hu"):
			tok = "%hu"
		case strings.HasPrefix(rem, "%hi"):
			tok = "%hi"
		case strings.HasPrefix(rem, "%u"), strings.HasPrefix(rem, "%i"),
			strings.HasPrefix(rem, "%c"), strings.HasPrefix(rem, "%s"):
			tok = rem[:2]
		default:
			continue
		}
		if pt, err := parseParamType(tok); err == nil {
			spec.Params = append(spec.Params, ParamSpec{
				Name:   fmt.Sprintf("arg%d", argIdx),
				Format: tok,
				Type:   pt,
			})
			argIdx++
			i += len(tok) - 1
		}
	}
	return spec
}

func parseParamType(f string) (ParamType, error) {
	switch f {
	case "%u":
		return ParamUint32, nil
	case "%i":
		return ParamInt32, nil
	case "%hu":
		return ParamUint16, nil
	case "%hi":
		return ParamInt16, nil
	case "%c":
		return ParamUint8, nil
	case "%*s", "%.*s", "%s":
		return ParamBytes, nil
	default:
		return 0, fmt.Errorf("unsupported format specifier %q", f)
	}
}

// Command returns the command spec for name.
func (d *Dictionary) Command(name string) (*MessageSpec, bool) {
	spec, ok := d.commandsByName[name]
	return spec, ok
}

// CommandByID returns the command spec for numeric wire ID.
func (d *Dictionary) CommandByID(id int32) (*MessageSpec, bool) {
	spec, ok := d.commandsByID[id]
	return spec, ok
}

// Response returns the response spec for name.
func (d *Dictionary) Response(name string) (*MessageSpec, bool) {
	spec, ok := d.responsesByName[name]
	return spec, ok
}

// ResponseByID returns the response spec for numeric wire ID.
func (d *Dictionary) ResponseByID(id int32) (*MessageSpec, bool) {
	spec, ok := d.responsesByID[id]
	return spec, ok
}

// CommandNames returns all command names in sorted order.
func (d *Dictionary) CommandNames() []string {
	out := make([]string, 0, len(d.commandsByName))
	for k := range d.commandsByName {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ResponseNames returns all response names in sorted order.
func (d *Dictionary) ResponseNames() []string {
	out := make([]string, 0, len(d.responsesByName))
	for k := range d.responsesByName {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Enumeration returns the named enumeration (e.g. "pin", "spi_bus", "i2c_bus", "static_string_id").
func (d *Dictionary) Enumeration(name string) (*Enumeration, bool) {
	e, ok := d.enumerations[name]
	return e, ok
}

// EnumerationNames returns all available enumeration names in sorted order.
func (d *Dictionary) EnumerationNames() []string {
	out := make([]string, 0, len(d.enumerations))
	for k := range d.enumerations {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ResolvePin resolves a pin name (e.g. "PA5", "ADC_TEMPERATURE") to its MCU pin ID.
func (d *Dictionary) ResolvePin(pin string) (uint32, error) {
	e, ok := d.enumerations["pin"]
	if !ok {
		return 0, fmt.Errorf("%w: no pin enumeration in dictionary", ErrUnknownPin)
	}
	v, ok := e.Value(pin)
	if !ok {
		return 0, fmt.Errorf("%w: %q", ErrUnknownPin, pin)
	}
	return uint32(v), nil
}

// PinName resolves a numeric MCU pin ID back to its symbolic pin name.
func (d *Dictionary) PinName(id uint32) (string, bool) {
	e, ok := d.enumerations["pin"]
	if !ok {
		return "", false
	}
	return e.Label(int32(id))
}

// EnumValue resolves a symbolic name within the given enumeration.
func (d *Dictionary) EnumValue(enumName, label string) (int32, error) {
	e, ok := d.enumerations[enumName]
	if !ok {
		return 0, fmt.Errorf("%w: enumeration %q not found", ErrUnknownEnum, enumName)
	}
	v, ok := e.Value(label)
	if !ok {
		return 0, fmt.Errorf("%w: %s=%q", ErrUnknownEnum, enumName, label)
	}
	return v, nil
}

// EnumName resolves a numeric ID back to its symbolic name within the given enumeration.
func (d *Dictionary) EnumName(enumName string, val int32) (string, bool) {
	e, ok := d.enumerations[enumName]
	if !ok {
		return "", false
	}
	return e.Label(val)
}

// StaticString resolves a static_string_id (used in shutdown / is_shutdown messages).
func (d *Dictionary) StaticString(id uint16) string {
	if s, ok := d.EnumName("static_string_id", int32(id)); ok {
		return s
	}
	return fmt.Sprintf("unknown static_string_id=%d", id)
}

// resolveParamEnum resolves a string value for a command parameter using the
// matching enumeration (exact name match or "*_pin" -> "pin").
func (d *Dictionary) resolveParamEnum(paramName, label string) (int32, error) {
	if e, ok := d.enumerations[paramName]; ok {
		if v, found := e.Value(label); found {
			return v, nil
		}
		return 0, fmt.Errorf("%w: %s=%q", ErrUnknownEnum, paramName, label)
	}
	if paramName == "pin" || strings.HasSuffix(paramName, "_pin") {
		v, err := d.ResolvePin(label)
		return int32(v), err
	}
	return 0, fmt.Errorf("%w: cannot resolve string %q for integer param %q", ErrInvalidParam, label, paramName)
}

// EncodeCommand encodes a named command and its parameters into wire bytes (excluding frame wrapper).
func (d *Dictionary) EncodeCommand(name string, params Params) ([]byte, error) {
	spec, ok := d.commandsByName[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownCommand, name)
	}
	return d.EncodeMessageSpec(spec, params)
}

// EncodeMessageSpec encodes a command or response described by spec into wire bytes.
func (d *Dictionary) EncodeMessageSpec(spec *MessageSpec, params Params) ([]byte, error) {
	out := make([]byte, 0, 16)
	out = AppendVLQ(out, int64(spec.ID))
	for _, p := range spec.Params {
		raw, ok := params[p.Name]
		if !ok {
			return nil, fmt.Errorf("%w: command %q missing param %q", ErrInvalidParam, spec.Name, p.Name)
		}
		var err error
		out, err = d.appendParam(out, spec.Name, p, raw)
		if err != nil {
			return nil, err
		}
	}
	if len(out) > MaxPayload {
		return nil, fmt.Errorf("%w: %q encoded to %d bytes (max %d)", ErrMessageTooLarge, spec.Name, len(out), MaxPayload)
	}
	return out, nil
}

func (d *Dictionary) appendParam(dst []byte, msgName string, p ParamSpec, raw any) ([]byte, error) {
	if p.Type == ParamBytes {
		var b []byte
		switch x := raw.(type) {
		case []byte:
			b = x
		case string:
			b = []byte(x)
		default:
			return nil, fmt.Errorf("%w: %s.%s expects []byte or string, got %T", ErrInvalidParam, msgName, p.Name, raw)
		}
		if len(b) > MaxPayload {
			return nil, fmt.Errorf("%w: %s.%s length %d exceeds max payload", ErrMessageTooLarge, msgName, p.Name, len(b))
		}
		dst = append(dst, byte(len(b)))
		return append(dst, b...), nil
	}

	var iv int64
	if s, ok := raw.(string); ok {
		resolved, err := d.resolveParamEnum(p.Name, s)
		if err != nil {
			return nil, fmt.Errorf("command %q param %q: %w", msgName, p.Name, err)
		}
		iv = int64(resolved)
	} else {
		var err error
		iv, err = toInt64(raw)
		if err != nil {
			return nil, fmt.Errorf("%w: %s.%s: %v", ErrInvalidParam, msgName, p.Name, err)
		}
	}

	switch p.Type {
	case ParamUint32:
		// Sign-cast uint32 to int32 so Klipper VLQ stays compact (1 byte for 0xffffffff)
		// and matches Klipper firmware command_parse_uint / command_encode_and_frame.
		return AppendVLQ(dst, int64(int32(uint32(iv)))), nil
	case ParamInt32:
		return AppendVLQ(dst, int64(int32(iv))), nil
	case ParamUint16:
		return AppendVLQ(dst, int64(uint16(iv))), nil
	case ParamInt16:
		return AppendVLQ(dst, int64(int16(iv))), nil
	case ParamUint8:
		return AppendVLQ(dst, int64(uint8(iv))), nil
	default:
		return nil, fmt.Errorf("%w: unknown param type %d", ErrInvalidParam, p.Type)
	}
}

func toInt64(v any) (int64, error) {
	switch x := v.(type) {
	case int:
		return int64(x), nil
	case int8:
		return int64(x), nil
	case int16:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case int64:
		return x, nil
	case uint:
		return int64(x), nil
	case uint8:
		return int64(x), nil
	case uint16:
		return int64(x), nil
	case uint32:
		return int64(x), nil
	case uint64:
		return int64(x), nil
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	default:
		return 0, fmt.Errorf("unsupported integer type %T", v)
	}
}

// DecodeResponse decodes a single response message from data at *pos.
func (d *Dictionary) DecodeResponse(data []byte, pos *int) (Message, error) {
	id, err := DecodeVLQ(data, pos)
	if err != nil {
		return Message{}, err
	}
	spec, ok := d.responsesByID[id]
	if !ok {
		return Message{ID: id}, fmt.Errorf("%w: id=%d", ErrUnknownResponse, id)
	}
	return decodeWithSpec(spec, data, pos)
}

// DecodeCommand decodes a single command message from data at *pos (useful for diagnostics/mocks).
func (d *Dictionary) DecodeCommand(data []byte, pos *int) (Message, error) {
	id, err := DecodeVLQ(data, pos)
	if err != nil {
		return Message{}, err
	}
	spec, ok := d.commandsByID[id]
	if !ok {
		return Message{ID: id}, fmt.Errorf("%w: id=%d", ErrUnknownCommand, id)
	}
	return decodeWithSpec(spec, data, pos)
}

// DecodeResponses decodes all concatenated response messages inside a frame payload.
// If an unknown response ID is encountered (e.g., before the full dictionary is loaded),
// decoding stops and all previously decoded messages are returned along with the error.
func (d *Dictionary) DecodeResponses(payload []byte) ([]Message, error) {
	var msgs []Message
	pos := 0
	for pos < len(payload) {
		msg, err := d.DecodeResponse(payload, &pos)
		if err != nil {
			return msgs, err
		}
		msgs = append(msgs, msg)
	}
	return msgs, nil
}

func decodeWithSpec(spec *MessageSpec, data []byte, pos *int) (Message, error) {
	params := make(Params, len(spec.Params))
	for _, p := range spec.Params {
		switch p.Type {
		case ParamBytes:
			if *pos >= len(data) {
				return Message{}, io.ErrUnexpectedEOF
			}
			l := int(data[*pos])
			*pos++
			if *pos+l > len(data) {
				return Message{}, io.ErrUnexpectedEOF
			}
			cp := make([]byte, l)
			copy(cp, data[*pos:*pos+l])
			*pos += l
			params[p.Name] = cp
		case ParamUint32:
			v, err := DecodeVLQ(data, pos)
			if err != nil {
				return Message{}, err
			}
			params[p.Name] = uint32(v)
		case ParamInt32:
			v, err := DecodeVLQ(data, pos)
			if err != nil {
				return Message{}, err
			}
			params[p.Name] = v
		case ParamUint16:
			v, err := DecodeVLQ(data, pos)
			if err != nil {
				return Message{}, err
			}
			params[p.Name] = uint16(v)
		case ParamInt16:
			v, err := DecodeVLQ(data, pos)
			if err != nil {
				return Message{}, err
			}
			params[p.Name] = int16(v)
		case ParamUint8:
			v, err := DecodeVLQ(data, pos)
			if err != nil {
				return Message{}, err
			}
			params[p.Name] = uint8(v)
		}
	}
	return Message{
		ID:     spec.ID,
		Name:   spec.Name,
		Params: params,
	}, nil
}
