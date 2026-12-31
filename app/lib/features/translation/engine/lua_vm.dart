import 'dart:convert';
import 'dart:ffi';
import 'dart:io';
import 'dart:typed_data';

import 'package:ffi/ffi.dart';

// Standard Lua 5.4 C API. Lua strings carry arbitrary bytes, not C strings;
// only symbol names and chunk names are NUL-terminated.
typedef _State = Pointer<Void>;
typedef _Callback = Int32 Function(_State);
typedef LuaCallback = int Function(LuaVm);

class _Api {
  _Api(this.library);

  final DynamicLibrary library;

  late final newState = library.lookupFunction<_State Function(), _State Function()>('luaL_newstate');
  late final openLibs = library.lookupFunction<Void Function(_State), void Function(_State)>('luaL_openlibs');
  late final close = library.lookupFunction<Void Function(_State), void Function(_State)>('lua_close');
  late final version = library.lookupFunction<Double Function(_State), double Function(_State)>('lua_version');
  late final load = library.lookupFunction<
      Int32 Function(_State, Pointer<Uint8>, UintPtr, Pointer<Utf8>, Pointer<Utf8>),
      int Function(_State, Pointer<Uint8>, int, Pointer<Utf8>, Pointer<Utf8>)>('luaL_loadbufferx');
  late final pcall = library.lookupFunction<
      Int32 Function(_State, Int32, Int32, Int32, IntPtr, Pointer<Void>),
      int Function(_State, int, int, int, int, Pointer<Void>)>('lua_pcallk');
  late final getTop = library.lookupFunction<Int32 Function(_State), int Function(_State)>('lua_gettop');
  late final setTop = library.lookupFunction<Void Function(_State, Int32), void Function(_State, int)>('lua_settop');
  late final absIndex = library.lookupFunction<Int32 Function(_State, Int32), int Function(_State, int)>('lua_absindex');
  late final checkStack = library.lookupFunction<Int32 Function(_State, Int32), int Function(_State, int)>('lua_checkstack');
  late final type = library.lookupFunction<Int32 Function(_State, Int32), int Function(_State, int)>('lua_type');
  late final getGlobal = library.lookupFunction<
      Int32 Function(_State, Pointer<Utf8>), int Function(_State, Pointer<Utf8>)>('lua_getglobal');
  late final setGlobal = library.lookupFunction<
      Void Function(_State, Pointer<Utf8>), void Function(_State, Pointer<Utf8>)>('lua_setglobal');
  late final getField = library.lookupFunction<
      Int32 Function(_State, Int32, Pointer<Utf8>), int Function(_State, int, Pointer<Utf8>)>('lua_getfield');
  late final setField = library.lookupFunction<
      Void Function(_State, Int32, Pointer<Utf8>), void Function(_State, int, Pointer<Utf8>)>('lua_setfield');
  late final createTable = library.lookupFunction<
      Void Function(_State, Int32, Int32), void Function(_State, int, int)>('lua_createtable');
  late final rawSetI = library.lookupFunction<
      Void Function(_State, Int32, Int64), void Function(_State, int, int)>('lua_rawseti');
  late final rawSet = library.lookupFunction<Void Function(_State, Int32), void Function(_State, int)>('lua_rawset');
  late final next = library.lookupFunction<Int32 Function(_State, Int32), int Function(_State, int)>('lua_next');
  late final setMetatable = library.lookupFunction<Int32 Function(_State, Int32), int Function(_State, int)>('lua_setmetatable');
  late final getMetatable = library.lookupFunction<Int32 Function(_State, Int32), int Function(_State, int)>('lua_getmetatable');
  late final pushNil = library.lookupFunction<Void Function(_State), void Function(_State)>('lua_pushnil');
  late final pushBoolean = library.lookupFunction<Void Function(_State, Int32), void Function(_State, int)>('lua_pushboolean');
  late final pushInteger = library.lookupFunction<Void Function(_State, Int64), void Function(_State, int)>('lua_pushinteger');
  late final pushNumber = library.lookupFunction<Void Function(_State, Double), void Function(_State, double)>('lua_pushnumber');
  late final pushString = library.lookupFunction<
      Pointer<Uint8> Function(_State, Pointer<Uint8>, UintPtr),
      Pointer<Uint8> Function(_State, Pointer<Uint8>, int)>('lua_pushlstring');
  late final pushLightUserdata = library.lookupFunction<
      Void Function(_State, Pointer<Void>), void Function(_State, Pointer<Void>)>('lua_pushlightuserdata');
  late final pushClosure = library.lookupFunction<
      Void Function(_State, Pointer<NativeFunction<_Callback>>, Int32),
      void Function(_State, Pointer<NativeFunction<_Callback>>, int)>('lua_pushcclosure');
  late final isInteger = library.lookupFunction<Int32 Function(_State, Int32), int Function(_State, int)>('lua_isinteger');
  late final toBoolean = library.lookupFunction<Int32 Function(_State, Int32), int Function(_State, int)>('lua_toboolean');
  late final toInteger = library.lookupFunction<
      Int64 Function(_State, Int32, Pointer<Int32>), int Function(_State, int, Pointer<Int32>)>('lua_tointegerx');
  late final toNumber = library.lookupFunction<
      Double Function(_State, Int32, Pointer<Int32>), double Function(_State, int, Pointer<Int32>)>('lua_tonumberx');
  late final toStringBytes = library.lookupFunction<
      Pointer<Uint8> Function(_State, Int32, Pointer<UintPtr>),
      Pointer<Uint8> Function(_State, int, Pointer<UintPtr>)>('lua_tolstring');
  late final toUserdata = library.lookupFunction<
      Pointer<Void> Function(_State, Int32), Pointer<Void> Function(_State, int)>('lua_touserdata');
}

/// One synchronous Lua state, confined to its creating isolate. Lua modules
/// come from the application bundle; local files are data, never code to load.
class LuaVm {
  LuaVm({String? libraryPath}) : _api = _Api(_openLibrary(libraryPath)) {
    _state = _api.newState();
    if (_state == nullptr) throw const LuaException('Could not allocate a Lua state');
    try {
      if (!_api.library.providesSymbol('lua_newuserdatauv') || _api.version(_state) != 504) {
        throw const LuaException('Lua 5.4 is required');
      }
      _api.openLibs(_state);
      evaluate('''
        package.searchers = { package.searchers[1] }
        package.path, package.cpath, package.loadlib = '', '', nil
        package.loaded.io, package.loaded.os, package.loaded.debug = nil, nil, nil
        package.loaded.coroutine = nil
        io, os, debug, coroutine, dofile, loadfile, load = nil, nil, nil, nil, nil, nil, nil
      ''', 'sandbox');
    } catch (_) {
      close();
      rethrow;
    }
  }

  final _Api _api;
  late final _State _state;
  final _callbacks = <NativeCallable<_Callback>>[];
  bool _closed = false;

  static const _nil = 0, _boolean = 1, _userdata = 2, _number = 3;
  static const _string = 4, _table = 5, _function = 6;
  static const _objectMarker = '__kizuna_json_object';
  static final _jsonNull = Pointer<Void>.fromAddress(1);
  static const _maxValueDepth = 64;

  static DynamicLibrary _openLibrary(String? path) {
    if (path != null && path.isNotEmpty) return DynamicLibrary.open(path);
    if (Platform.isIOS) return DynamicLibrary.process();
    if (Platform.isMacOS) {
      final process = DynamicLibrary.process();
      if (process.providesSymbol('luaL_newstate')) return process;
      final frameworks = File(Platform.resolvedExecutable).parent.parent;
      final path = '${frameworks.path}/Frameworks/libkizunalua.dylib';
      return DynamicLibrary.open(path);
    }
    if (Platform.isWindows) {
      final exe = File(Platform.resolvedExecutable).parent;
      return DynamicLibrary.open('${exe.path}${Platform.pathSeparator}kizunalua.dll');
    }
    if (Platform.isLinux) {
      final exe = File(Platform.resolvedExecutable).parent;
      final bundled = File('${exe.path}/lib/libkizunalua.so');
      if (bundled.existsSync()) return DynamicLibrary.open(bundled.path);
    }
    return DynamicLibrary.open('libkizunalua.so');
  }

  void close() {
    if (_closed) return;
    _closed = true;
    try {
      _api.close(_state);
    } finally {
      for (final callback in _callbacks) {
        callback.close();
      }
    }
  }

  void evaluate(String source, String name) => _withStack(() {
        _load(source, name);
        _protectedCall(0, 0, name);
      });

  /// Populate Lua's in-memory module loader rather than opening a package path.
  void preload(String name, String source) => _withStack(() {
        _named('package', (key) => _api.getGlobal(_state, key));
        _named('preload', (key) => _api.getField(_state, -1, key));
        _load(source, name);
        _named(name, (key) => _api.setField(_state, -2, key));
      });

  void loadModule(String name, String global) => _withStack(() {
        _named('require', (key) => _api.getGlobal(_state, key));
        push(name);
        _protectedCall(1, 1, name);
        _named(global, (key) => _api.setGlobal(_state, key));
      });

  void installHost(Map<String, LuaCallback> functions) => _withStack(() {
        _checkStack(5);
        _api.createTable(_state, 0, functions.length + 1);
        _api.pushLightUserdata(_state, _jsonNull);
        _named('json_null', (key) => _api.setField(_state, -2, key));
        for (final entry in functions.entries) {
          // A C callback may not longjmp through a Dart frame. Report a failed
          // primitive as (nil, error) for the Lua caller to handle instead.
          final callback = NativeCallable<_Callback>.isolateLocal((state) {
            final top = _api.getTop(state);
            try {
              return entry.value(this);
            } catch (error) {
              _api.setTop(state, top);
              push(null);
              push(error is FormatException ? error.message : 'Host ${entry.key} failed');
              return 2;
            }
          }, exceptionalReturn: 0);
          _callbacks.add(callback);
          _api.pushClosure(_state, callback.nativeFunction, 0);
          _named(entry.key, (key) => _api.setField(_state, -2, key));
        }
        _named('host', (key) => _api.setGlobal(_state, key));
      });

  T call<T>(String global, String function, List<Object?> args,
      T Function(LuaVm vm, int index) read, {int results = 1}) => _withStack(() {
        if (_named(global, (key) => _api.getGlobal(_state, key)) != _table ||
            _named(function, (key) => _api.getField(_state, -1, key)) != _function) {
          throw LuaException('Missing Lua entry point $global.$function');
        }
        _checkStack(args.length + results + 4);
        for (final arg in args) {
          push(arg);
        }
        _protectedCall(args.length, results, '$global.$function');
        return read(this, -results);
      });

  String string(int index) {
    final data = _borrowBytes(index);
    return utf8.decode(data, allowMalformed: true);
  }

  Uint8List bytes(int index) => Uint8List.fromList(_borrowBytes(index));

  // The pointer stays valid while the value is on the Lua stack. Only the
  // decoder uses this internal view; callers retaining bytes take a copy.
  Uint8List _borrowBytes(int index) {
    if (_api.type(_state, index) != _string) throw const LuaException('Expected a Lua string');
    final size = calloc<UintPtr>();
    try {
      final pointer = _api.toStringBytes(_state, index, size);
      return pointer.asTypedList(size.value);
    } finally {
      calloc.free(size);
    }
  }

  Uint8List? optionalBytes(int index) => _api.type(_state, index) == _nil ? null : bytes(index);

  int integer(int index) => _api.toInteger(_state, index, nullptr);

  void push(Object? value, {bool json = false, int depth = 0}) {
    if (depth > _maxValueDepth) throw const LuaException('Value nesting limit exceeded');
    _checkStack(5);
    switch (value) {
      case null:
        if (json) {
          _api.pushLightUserdata(_state, _jsonNull);
        } else {
          _api.pushNil(_state);
        }
      case bool():
        _api.pushBoolean(_state, value ? 1 : 0);
      case int():
        _api.pushInteger(_state, value);
      case double():
        _api.pushNumber(_state, value);
      case String():
        _withBytes(utf8.encode(value), (ptr, length) => _api.pushString(_state, ptr, length));
      case Uint8List():
        _withBytes(value, (ptr, length) => _api.pushString(_state, ptr, length));
      case List():
        _api.createTable(_state, value.length, 0);
        for (var i = 0; i < value.length; i++) {
          push(value[i], json: json, depth: depth + 1);
          _api.rawSetI(_state, -2, i + 1);
        }
      case Map():
        _api.createTable(_state, 0, value.length);
        if (json && value.isEmpty) {
          _api.createTable(_state, 0, 1);
          _api.pushBoolean(_state, 1);
          _named(_objectMarker, (key) => _api.setField(_state, -2, key));
          _api.setMetatable(_state, -2);
        }
        for (final entry in value.entries) {
          if (entry.key is! String) throw const LuaException('Expected a string map key');
          push(entry.key, depth: depth + 1);
          push(entry.value, json: json, depth: depth + 1);
          _api.rawSet(_state, -3);
        }
      default:
        throw LuaException('Cannot send ${value.runtimeType} to Lua');
    }
  }

  Object? read(int index, [int depth = 0]) {
    if (depth > _maxValueDepth) throw const LuaException('Value nesting limit exceeded');
    switch (_api.type(_state, index)) {
      case _nil:
        return null;
      case _userdata:
        if (_api.toUserdata(_state, index) == _jsonNull) return null;
      case _boolean:
        return _api.toBoolean(_state, index) != 0;
      case _number:
        return _api.isInteger(_state, index) != 0 ? integer(index) : _api.toNumber(_state, index, nullptr);
      case _string:
        return string(index);
      case _table:
        return _readTable(index, depth + 1);
    }
    throw const LuaException('Unsupported Lua value');
  }

  Object _readTable(int index, int depth) {
    final table = _api.absIndex(_state, index);
    _checkStack(4);
    final entries = <Object, Object?>{};
    _api.pushNil(_state);
    while (_api.next(_state, table) != 0) {
      // Converting a numeric key with lua_tolstring changes the key in place,
      // making the next lua_next invalid. Preserve it until traversal ends.
      final keyType = _api.type(_state, -2);
      final Object key;
      if (keyType == _string) {
        key = string(-2);
      } else if (keyType == _number && _api.isInteger(_state, -2) != 0) {
        key = integer(-2);
      } else {
        throw const LuaException('Unsupported Lua table key');
      }
      entries[key] = read(-1, depth);
      _api.setTop(_state, -2);
    }
    if (entries.isEmpty && _api.getMetatable(_state, table) != 0) {
      _named(_objectMarker, (key) => _api.getField(_state, -1, key));
      final marked = _api.toBoolean(_state, -1) != 0;
      _api.setTop(_state, -3);
      if (marked) return <String, Object?>{};
    }
    if (entries.keys.every((key) => key is int && key > 0 && key <= entries.length)) {
      return <Object?>[for (var i = 1; i <= entries.length; i++) entries[i]];
    }
    if (entries.keys.any((key) => key is! String)) {
      throw const LuaException('Expected a dense array or string-keyed table');
    }
    return <String, Object?>{
      for (final entry in entries.entries) (entry.key as String): entry.value,
    };
  }

  void _load(String source, String name) {
    final status = _withBytes(utf8.encode(source), (data, size) =>
        _named('@$name', (chunk) => _named('t', (mode) =>
            _api.load(_state, data, size, chunk, mode))));
    if (status != 0) throw LuaException('$name: ${_error()}');
  }

  void _protectedCall(int args, int results, String name) {
    if (_api.pcall(_state, args, results, 0, 0, nullptr) != 0) {
      throw LuaException('$name: ${_error()}');
    }
  }

  String _error() => _api.type(_state, -1) == _string ? string(-1) : 'Lua execution failed';

  void _checkStack(int slots) {
    if (_api.checkStack(_state, slots) == 0) throw const LuaException('Lua stack limit exceeded');
  }

  T _withStack<T>(T Function() action) {
    final top = _api.getTop(_state);
    try {
      return action();
    } finally {
      _api.setTop(_state, top);
    }
  }

  static T _named<T>(String value, T Function(Pointer<Utf8>) action) {
    final pointer = value.toNativeUtf8();
    try {
      return action(pointer);
    } finally {
      malloc.free(pointer);
    }
  }

  static T _withBytes<T>(List<int> bytes, T Function(Pointer<Uint8>, int) action) {
    final pointer = malloc<Uint8>(bytes.isEmpty ? 1 : bytes.length);
    try {
      if (bytes.isNotEmpty) pointer.asTypedList(bytes.length).setAll(0, bytes);
      return action(pointer, bytes.length);
    } finally {
      malloc.free(pointer);
    }
  }
}

class LuaException implements Exception {
  const LuaException(this.message);

  final String message;

  @override
  String toString() => message;
}
