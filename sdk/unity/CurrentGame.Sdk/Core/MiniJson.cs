using System;
using System.Collections;
using System.Collections.Generic;
using System.Globalization;
using System.Text;

namespace CurrentGame.Sdk.Core
{
    /// <summary>
    /// Minimal AOT-safe JSON parser/serializer (zero Reflection.Emit, zero dynamic) compatible with Unity IL2CPP.
    /// </summary>
    public static class MiniJson
    {
        public static object? Deserialize(string? json)
        {
            if (string.IsNullOrEmpty(json))
                return null;
            return Parser.Parse(json!);
        }

        public static Dictionary<string, object?>? DeserializeObject(string? json)
        {
            return Deserialize(json) as Dictionary<string, object?>;
        }

        public static string Serialize(object? obj)
        {
            return Serializer.Serialize(obj);
        }

        public static string GetString(Dictionary<string, object?>? dict, string key, string fallback = "")
        {
            if (dict != null && dict.TryGetValue(key, out var v) && v != null)
                return v is string s ? s : Convert.ToString(v, CultureInfo.InvariantCulture) ?? fallback;
            return fallback;
        }

        public static long GetLong(Dictionary<string, object?>? dict, string key, long fallback = 0)
        {
            if (dict != null && dict.TryGetValue(key, out var v) && v != null)
            {
                if (v is long l) return l;
                if (v is int i) return i;
                if (v is double d) return (long)d;
                if (long.TryParse(Convert.ToString(v, CultureInfo.InvariantCulture), out var parsed)) return parsed;
            }
            return fallback;
        }

        public static int GetInt(Dictionary<string, object?>? dict, string key, int fallback = 0)
            => (int)GetLong(dict, key, fallback);

        public static bool GetBool(Dictionary<string, object?>? dict, string key, bool fallback = false)
        {
            if (dict != null && dict.TryGetValue(key, out var v) && v != null)
            {
                if (v is bool b) return b;
                if (bool.TryParse(Convert.ToString(v, CultureInfo.InvariantCulture), out var parsed)) return parsed;
            }
            return fallback;
        }

        public static Dictionary<string, object?>? GetDict(Dictionary<string, object?>? dict, string key)
        {
            if (dict != null && dict.TryGetValue(key, out var v))
                return v as Dictionary<string, object?>;
            return null;
        }

        public static List<object?>? GetList(Dictionary<string, object?>? dict, string key)
        {
            if (dict != null && dict.TryGetValue(key, out var v))
                return v as List<object?>;
            return null;
        }

        public static Dictionary<string, string> GetStringMap(Dictionary<string, object?>? dict, string key)
        {
            var result = new Dictionary<string, string>();
            var sub = GetDict(dict, key);
            if (sub == null) return result;
            foreach (var kv in sub)
            {
                if (kv.Value != null)
                    result[kv.Key] = Convert.ToString(kv.Value, CultureInfo.InvariantCulture) ?? "";
            }
            return result;
        }

        private sealed class Parser
        {
            private readonly string _json;
            private int _index;

            private Parser(string json) => _json = json;

            public static object? Parse(string json)
            {
                var p = new Parser(json);
                return p.ParseValue();
            }

            private void SkipWhitespace()
            {
                while (_index < _json.Length && char.IsWhiteSpace(_json[_index]))
                    _index++;
            }

            private object? ParseValue()
            {
                SkipWhitespace();
                if (_index >= _json.Length) return null;
                char c = _json[_index];
                switch (c)
                {
                    case '{': return ParseObject();
                    case '[': return ParseArray();
                    case '"': return ParseString();
                    case 't':
                        if (Match("true")) return true;
                        throw new FormatException("Invalid token at " + _index);
                    case 'f':
                        if (Match("false")) return false;
                        throw new FormatException("Invalid token at " + _index);
                    case 'n':
                        if (Match("null")) return null;
                        throw new FormatException("Invalid token at " + _index);
                    default:
                        return ParseNumber();
                }
            }

            private bool Match(string literal)
            {
                if (_index + literal.Length > _json.Length) return false;
                for (int i = 0; i < literal.Length; i++)
                    if (_json[_index + i] != literal[i]) return false;
                _index += literal.Length;
                return true;
            }

            private Dictionary<string, object?> ParseObject()
            {
                var dict = new Dictionary<string, object?>();
                _index++; // '{'
                while (true)
                {
                    SkipWhitespace();
                    if (_index >= _json.Length) throw new FormatException("Unterminated object");
                    if (_json[_index] == '}') { _index++; return dict; }
                    string key = ParseString();
                    SkipWhitespace();
                    if (_index >= _json.Length || _json[_index] != ':') throw new FormatException("Expected ':'");
                    _index++;
                    dict[key] = ParseValue();
                    SkipWhitespace();
                    if (_index >= _json.Length) throw new FormatException("Unterminated object");
                    if (_json[_index] == ',') { _index++; continue; }
                    if (_json[_index] == '}') { _index++; return dict; }
                    throw new FormatException("Expected ',' or '}'");
                }
            }

            private List<object?> ParseArray()
            {
                var list = new List<object?>();
                _index++; // '['
                while (true)
                {
                    SkipWhitespace();
                    if (_index >= _json.Length) throw new FormatException("Unterminated array");
                    if (_json[_index] == ']') { _index++; return list; }
                    list.Add(ParseValue());
                    SkipWhitespace();
                    if (_index >= _json.Length) throw new FormatException("Unterminated array");
                    if (_json[_index] == ',') { _index++; continue; }
                    if (_json[_index] == ']') { _index++; return list; }
                    throw new FormatException("Expected ',' or ']'");
                }
            }

            private string ParseString()
            {
                if (_json[_index] != '"') throw new FormatException("Expected '\"'");
                _index++;
                var sb = new StringBuilder();
                while (_index < _json.Length)
                {
                    char c = _json[_index++];
                    if (c == '"') return sb.ToString();
                    if (c == '\\')
                    {
                        if (_index >= _json.Length) throw new FormatException("Unterminated escape");
                        char esc = _json[_index++];
                        switch (esc)
                        {
                            case '"': sb.Append('"'); break;
                            case '\\': sb.Append('\\'); break;
                            case '/': sb.Append('/'); break;
                            case 'b': sb.Append('\b'); break;
                            case 'f': sb.Append('\f'); break;
                            case 'n': sb.Append('\n'); break;
                            case 'r': sb.Append('\r'); break;
                            case 't': sb.Append('\t'); break;
                            case 'u':
                                if (_index + 4 > _json.Length) throw new FormatException("Invalid unicode escape");
                                var hex = _json.Substring(_index, 4);
                                _index += 4;
                                sb.Append((char)Convert.ToUInt16(hex, 16));
                                break;
                            default:
                                sb.Append(esc);
                                break;
                        }
                    }
                    else
                    {
                        sb.Append(c);
                    }
                }
                throw new FormatException("Unterminated string");
            }

            private object ParseNumber()
            {
                int start = _index;
                bool isFloat = false;
                while (_index < _json.Length)
                {
                    char c = _json[_index];
                    if (c == '.' || c == 'e' || c == 'E') isFloat = true;
                    if (char.IsDigit(c) || c == '-' || c == '+' || c == '.' || c == 'e' || c == 'E')
                        _index++;
                    else
                        break;
                }
                string token = _json.Substring(start, _index - start);
                if (!isFloat && long.TryParse(token, NumberStyles.Integer, CultureInfo.InvariantCulture, out var l))
                    return l;
                if (double.TryParse(token, NumberStyles.Float, CultureInfo.InvariantCulture, out var d))
                    return d;
                throw new FormatException("Invalid number: " + token);
            }
        }

        private sealed class Serializer
        {
            private readonly StringBuilder _sb = new StringBuilder();

            public static string Serialize(object? obj)
            {
                var s = new Serializer();
                s.WriteValue(obj);
                return s._sb.ToString();
            }

            private void WriteValue(object? val)
            {
                if (val == null) { _sb.Append("null"); return; }
                if (val is string str) { WriteString(str); return; }
                if (val is bool b) { _sb.Append(b ? "true" : "false"); return; }
                if (val is IDictionary dict)
                {
                    _sb.Append('{');
                    bool first = true;
                    foreach (DictionaryEntry e in dict)
                    {
                        if (!first) _sb.Append(',');
                        first = false;
                        WriteString(Convert.ToString(e.Key, CultureInfo.InvariantCulture) ?? "");
                        _sb.Append(':');
                        WriteValue(e.Value);
                    }
                    _sb.Append('}');
                    return;
                }
                if (val is IEnumerable list)
                {
                    _sb.Append('[');
                    bool first = true;
                    foreach (var item in list)
                    {
                        if (!first) _sb.Append(',');
                        first = false;
                        WriteValue(item);
                    }
                    _sb.Append(']');
                    return;
                }
                if (val is double d)
                    _sb.Append(d.ToString("R", CultureInfo.InvariantCulture));
                else if (val is float f)
                    _sb.Append(f.ToString("R", CultureInfo.InvariantCulture));
                else if (val is IFormattable fmt)
                    _sb.Append(fmt.ToString(null, CultureInfo.InvariantCulture));
                else
                    WriteString(val.ToString() ?? "");
            }

            private void WriteString(string str)
            {
                _sb.Append('"');
                foreach (char c in str)
                {
                    switch (c)
                    {
                        case '"': _sb.Append("\\\""); break;
                        case '\\': _sb.Append("\\\\"); break;
                        case '\b': _sb.Append("\\b"); break;
                        case '\f': _sb.Append("\\f"); break;
                        case '\n': _sb.Append("\\n"); break;
                        case '\r': _sb.Append("\\r"); break;
                        case '\t': _sb.Append("\\t"); break;
                        default:
                            if (c < 0x20)
                                _sb.Append("\\u").Append(((int)c).ToString("x4"));
                            else
                                _sb.Append(c);
                            break;
                    }
                }
                _sb.Append('"');
            }
        }
    }
}
