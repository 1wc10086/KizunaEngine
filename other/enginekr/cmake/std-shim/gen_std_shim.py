#!/usr/bin/env python3
"""Regenerate cmake/std-shim/std.cppm for SDKs that ship no libc++ std module.

Includes every standard header in the global module fragment (guarded with
__has_include) against the target SDK's own libc++ headers, and re-exports the
std names used by enginekr's module sources — expanding `namespace fs =
std::filesystem` aliases and including the full std::filesystem namespace
surface so aliased callers don't miss declarations.

    python3 cmake/std-shim/gen_std_shim.py
"""
from __future__ import annotations
import pathlib
import re

HERE = pathlib.Path(__file__).resolve().parent
ROOT = HERE.parents[1]

HEADERS = ['__config', 'algorithm', 'any', 'array', 'atomic', 'barrier', 'bit', 'bitset', 'cassert', 'cctype', 'cerrno', 'cfenv', 'cfloat', 'charconv', 'chrono', 'cinttypes', 'climits', 'clocale', 'cmath', 'codecvt', 'compare', 'complex', 'concepts', 'condition_variable', 'coroutine', 'csetjmp', 'csignal', 'cstdarg', 'cstddef', 'cstdint', 'cstdio', 'cstdlib', 'cstring', 'ctime', 'cuchar', 'cwchar', 'cwctype', 'deque', 'exception', 'execution', 'expected', 'filesystem', 'format', 'forward_list', 'fstream', 'functional', 'future', 'initializer_list', 'iomanip', 'ios', 'iosfwd', 'iostream', 'istream', 'iterator', 'latch', 'limits', 'list', 'locale', 'map', 'mdspan', 'memory', 'memory_resource', 'mutex', 'new', 'numbers', 'numeric', 'optional', 'ostream', 'print', 'queue', 'random', 'ranges', 'ratio', 'regex', 'scoped_allocator', 'semaphore', 'set', 'shared_mutex', 'source_location', 'span', 'sstream', 'stack', 'stdexcept', 'stop_token', 'streambuf', 'string', 'string_view', 'strstream', 'syncstream', 'system_error', 'thread', 'tuple', 'type_traits', 'typeindex', 'typeinfo', 'unordered_map', 'unordered_set', 'utility', 'valarray', 'variant', 'vector', 'version']
ROOT_OPS = ['operator!=', 'operator%', 'operator&', 'operator&&', 'operator&=', 'operator*', 'operator+', 'operator-', 'operator/', 'operator<', 'operator<<', 'operator<<=', 'operator<=', 'operator<=>', 'operator==', 'operator>', 'operator>=', 'operator>>', 'operator>>=', 'operator^', 'operator^=', 'operator|', 'operator|=', 'operator||', 'operator~']
ADL_NAMES = ['swap', 'begin', 'end', 'cbegin', 'cend', 'rbegin', 'rend', 'size', 'data', 'empty', 'get', 'move', 'forward', 'exchange', 'as_const', 'distance', 'next', 'prev', 'to_string', 'to_chars', 'from_chars', 'getline', 'hash', 'less', 'greater', 'equal_to']
CHRONO_OPS = ['operator%', 'operator*', 'operator+', 'operator-', 'operator/', 'operator<', 'operator<=', 'operator>', 'operator>=', 'operator==', 'operator<<', 'operator<=>']
FS_OPS = []
FS_NAMES = ['absolute', 'begin', 'canonical', 'copy', 'copy_file', 'copy_options', 'copy_symlink', 'create_directories', 'create_directory', 'create_directory_symlink', 'create_hard_link', 'create_symlink', 'current_path', 'directory_entry', 'directory_iterator', 'directory_options', 'end', 'equivalent', 'exists', 'file_size', 'file_status', 'file_type', 'filesystem_error', 'hard_link_count', 'hash_value', 'is_block_file', 'is_character_file', 'is_directory', 'is_empty', 'is_fifo', 'is_other', 'is_regular_file', 'is_socket', 'is_symlink', 'last_write_time', 'perm_options', 'permissions', 'perms', 'proximate', 'read_symlink', 'recursive_directory_iterator', 'relative', 'remove', 'remove_all', 'rename', 'resize_file', 'space', 'space_info', 'status', 'status_known', 'swap', 'symlink_status', 'temp_directory_path', 'u8path', 'weakly_canonical']
SCAN_GLOBS = ['include/**/*.cppm', 'src/**/*.cpp', 'src/**/*.mm', 'utility/include/**/*.cppm', 'utility/src/**/*.cpp', 'ffi/**/*.cpp', 'ffi/**/*.mm', 'ffi/**/*.cppm', 'ffi/**/*.h', 'third_party/include/**/*.cppm', 'third_party/src/**/*.cpp', 'third_party/include/**/*.h', 'third_party/krkr_engine/plugins/psdfile/**/*.cpp', 'third_party/krkr_engine/plugins/psdfile/**/*.cppm', 'third_party/krkr_engine/plugins/psdfile/**/*.h']
STD_NAMESPACES = {'placeholders', 'string_literals', 'string_view_literals', 'numbers', 'pmr', 'views', 'chrono', 'chrono_literals', 'literals', 'ranges', 'execution', 'this_thread', 'rel_ops', 'complex_literals', 'filesystem'}

def main() -> None:
    texts = []
    alias_map = {}
    for pat in SCAN_GLOBS:
        for p in sorted(ROOT.glob(pat)):
            t = re.sub(r"/\*.*?\*/|//[^\n]*", "", p.read_text(errors="replace"), flags=re.S)
            texts.append(t)
            for m in re.finditer(r"namespace\s+(\w+)\s*=\s*std(?:::([\w]+))?;", t):
                alias_map[m.group(1)] = m.group(2) or ""
    roots, nested, literals = set(), {}, False
    for t in texts:
        for m in re.finditer(r"(?<![A-Za-z0-9_:])std::([A-Za-z_]\w*)(?:::([A-Za-z_]\w*))?", t):
            head, tail = m.group(1), m.group(2)
            if tail is None:
                if not t[m.end():].startswith("::"):
                    roots.add(head)
            else:
                nested.setdefault(head, set()).add(tail)
        for al, target_ns in alias_map.items():
            for m in re.finditer(r"(?<![A-Za-z0-9_:])" + re.escape(al) + r"::([A-Za-z_]\w*)", t):
                if target_ns:
                    nested.setdefault(target_ns, set()).add(m.group(1))
                else:
                    roots.add(m.group(1))
        if re.search(r"(?<![A-Za-z0-9_:])using\s+namespace\s+std::(literals|chrono_literals|string_literals|string_view_literals)\b", t):
            literals = True
    for h in list(nested):
        if h not in STD_NAMESPACES:
            roots.add(h)
            del nested[h]
    roots -= STD_NAMESPACES
    nested["filesystem"] = nested.get("filesystem", set()) | set(FS_NAMES)
    lines = ["module;", ""]
    for h in HEADERS:
        lines += [f"#if __has_include(<{h}>)", f"#include <{h}>", "#endif"]
    lines += ["", "export module std;", "", "export namespace std {"]
    lines += [f"    using std::{n};" for n in sorted(roots)]
    lines += [f"    using std::{o};" for o in ROOT_OPS]
    lines += [f"    using std::{n};" for n in ADL_NAMES]
    lines.append("}")
    for ns in sorted(nested):
        lines += ["", f"export namespace std::{ns} {{"]
        lines += [f"    using std::{ns}::{n};" for n in sorted(nested[ns])]
        if ns == "chrono":
            lines += [f"    using std::chrono::{o};" for o in CHRONO_OPS]
        if ns == "filesystem":
            lines += [f"    using std::filesystem::{o};" for o in FS_OPS]
        lines.append("}")
    if literals:
        lines += ["", "export using namespace std::literals;"]
    out = HERE / "std.cppm"
    out.write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(f"wrote {out}")

if __name__ == "__main__":
    main()
