package effectgateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

var errStrictJSON = errors.New("strict JSON object required")

// decodeStrictObject validates one UTF-8 JSON object, rejects duplicate keys,
// null values (when allowNull is false), and trailing data, then decodes into
// dst with unknown fields rejected.
func decodeStrictObject(raw []byte, dst any, allowNull bool) error {
	if len(raw) == 0 || !utf8.Valid(raw) {
		return errStrictJSON
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return errStrictJSON
	}
	seen := make(map[string]bool)
	for d.More() {
		keyTok, err := d.Token()
		key, ok := keyTok.(string)
		if err != nil || !ok || seen[key] {
			return errStrictJSON
		}
		seen[key] = true
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return errStrictJSON
		}
		if !allowNull && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return errStrictJSON
		}
	}
	tok, err = d.Token()
	if err != nil || tok != json.Delim('}') {
		return errStrictJSON
	}
	if _, err := d.Token(); err != io.EOF {
		return errStrictJSON
	}
	strict := json.NewDecoder(bytes.NewReader(raw))
	strict.DisallowUnknownFields()
	if err := strict.Decode(dst); err != nil {
		return errStrictJSON
	}
	if _, err := strict.Token(); err != io.EOF {
		return errStrictJSON
	}
	return nil
}

// strictObjectFields returns the raw field map of one exact JSON object.
func strictObjectFields(raw []byte, allowNull bool) (map[string]json.RawMessage, error) {
	if len(raw) == 0 || !utf8.Valid(raw) {
		return nil, errStrictJSON
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	tok, err := d.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, errStrictJSON
	}
	fields := make(map[string]json.RawMessage)
	for d.More() {
		keyTok, err := d.Token()
		key, ok := keyTok.(string)
		if err != nil || !ok || fields[key] != nil {
			return nil, errStrictJSON
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, errStrictJSON
		}
		if !allowNull && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return nil, errStrictJSON
		}
		fields[key] = value
	}
	tok, err = d.Token()
	if err != nil || tok != json.Delim('}') {
		return nil, errStrictJSON
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errStrictJSON
	}
	return fields, nil
}

// rejectJSONNulls rejects any null value anywhere inside one JSON value.
func rejectJSONNulls(raw []byte) error {
	if len(raw) == 0 || !utf8.Valid(raw) {
		return errStrictJSON
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return errStrictJSON
		}
		switch value := tok.(type) {
		case nil:
			return errStrictJSON
		case json.Delim:
			switch value {
			case '{':
				for dec.More() {
					key, err := dec.Token()
					if err != nil {
						return errStrictJSON
					}
					if _, ok := key.(string); !ok {
						return errStrictJSON
					}
					if err := walk(); err != nil {
						return err
					}
				}
				end, err := dec.Token()
				if err != nil || end != json.Delim('}') {
					return errStrictJSON
				}
			case '[':
				for dec.More() {
					if err := walk(); err != nil {
						return err
					}
				}
				end, err := dec.Token()
				if err != nil || end != json.Delim(']') {
					return errStrictJSON
				}
			default:
				return errStrictJSON
			}
		}
		return nil
	}
	if err := walk(); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errStrictJSON
	}
	return nil
}

// strictObjectNoNullsExcept rejects top-level and nested null values, except
// an explicit top-level null for the named keys.
func strictObjectNoNullsExcept(raw []byte, allowed map[string]bool) error {
	fields, err := strictObjectFields(raw, true)
	if err != nil {
		return err
	}
	for key, value := range fields {
		if allowed[key] && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			continue
		}
		if err := rejectJSONNulls(value); err != nil {
			return err
		}
	}
	return nil
}
