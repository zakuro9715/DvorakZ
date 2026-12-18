Translated from [/docs/config.md](/docs/config.md)

# 設定リファレンス

## 形式

DvorakZ は TOML ファイルで設定します。

## 概要

- 1 レイヤーにつき 1 テーブル。
- DvorakZ は `[meta]` テーブルで設定します。
- いくつかの特別な文字列があります。
- 接頭辞付きの文字列リテラルには特別な意味があります。
    - `#keyword` は定義済みの キーワード です。

## 例

```toml
# グローバル設定
[meta]
# DvorakZ 自体を設定します。

# ソース定義のテーブル名。既定値は `src` です。
# キーの重複を避けるため、`src='src'` は省略します。
# src='mysource'

# テーブル名で起動時のレイヤーを選びます。
default="qwerty"

# レイヤーの順序を定義します。`#next` と `#prev` キーワードで使用します。
#order=['qwerty', 'dvorak']

[global]
remaps={ caps = 'ctrl', "0" = "@dv" }

[global.actions]
dv= { layer-switch = ['dvorak'] }

[src]
# ソースレイヤーを定義します。このレイヤーはリマップ元として使われます。
def=[
    'grv', '1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '-', '=', 'bspc',
    'tab', 'q', 'w', 'e', 'r', 't', 'y', 'u', 'i', 'o', 'p', '[', ']', '\',
    'caps', 'a', 's', 'd', 'f', 'g', 'h', 'j', 'k', 'l', ';', "{'}", 'ret',
    'lsft', 'z', 'x', 'c', 'v', 'b', 'n', 'm', ',', '.', '/', 'rsft',
    'lctl', 'lmet', 'lalt', 'spc', 'ralt', 'rmet', 'rctl',
]

[qwerty]
# リマップはなく、`src` をそのまま継承します。

[dvorak]
# 文字列リテラルでレイヤーを定義します。区切り文字は `|`、空白、またはコンマです。
def='''
# 区切り文字は `|` または空白です。
_ 1 2 3 4 5 6 7 8 9 0 [ ] _
_|'|,|.|p|y|f|g|c|r|l|/|=|\
_|a|o|e|u|i|d|h|t|n|s|-|`|_
_|;|q|j|k|x|b|m|w|v|z|_
_, _, _, _, _, _, _,
'''
```

## 解決済みの設定を表示する

`dvorakz --print-config` を実行します。

ターミナル出力には構文の強調表示が適用されます。パイプやリダイレクトにはプレーンな TOML が出力されます。ターミナルで強調表示を無効にするには `NO_COLOR=1` を設定します。`TERM=dumb` の場合も強調表示は無効になります。

<a id="include"></a>

## インクルード

`include` キーで他のファイルを読み込みます。値には文字列または文字列の配列を指定できます。

```toml
include = "base.toml"
# または
include = [
    "base1.toml",
    "base2.toml",
]
```

`include` はトップレベルで宣言します。相対パスは、宣言したファイルのディレクトリを基準に解決されます。絶対パスと入れ子のインクルードもサポートされます。

ファイルは列挙順にマージされ、`include` を宣言したファイルは最後にマージされます。テーブルは再帰的にマージされます。値が競合した場合は後の値が優先されます。配列は全体が置き換えられます。

インクルード先は通常のファイルでなければなりません。設定の読み込み 1 回につき、同じファイルへの参照も含めて最大 256 件のインクルードを読み込めます。設定の診断にはインクルード先のソース行が表示されることがあります。信頼できるインクルード宣言とファイルを使用してください。

インクルードされたファイルは、ファイルをまたぐ単一のスナップショットとしてではなく、読み込みや再読み込みのたびに順番に読み込まれます。複数の設定ファイルを 1 回の更新として公開するには、新しいインクルード先を新しいパスに用意し、それらを参照するルートファイルをアトミックに置き換えます。

### 例

```toml
# base1.toml
[meta]
default = "base"
[src]
def = "1 2 3"
[base]
def = "a b c"
```

```toml
# base2.toml
[base.remaps]
a = "b"
```

```toml
# config.toml
include = ["base1.toml", "base2.toml"]
[base.remaps]
x = "y"
```

結果は次のようになります。

```toml
[meta]
default = 'base'
[src]
def = '1 2 3'
[base]
def = 'a b c'
[base.remaps]
a = "b"
x = "y"
```

関連項目

- [/tests/include-single.toml](/tests/include-single.toml)
- [/tests/include-multi.toml](/tests/include-multi.toml).
- [/tests/include-override.toml](/tests/include-override.toml).

<a id="resolve-flow"></a>

## 解決の流れ

### リマップ

リマップの各段階では、前の段階で生成されたキーを使用します。単一キーのリマップは次の段階に進みます。`@action` 参照、[インラインアクション](#inline-actions)、または修飾キーの組み合わせを出力先とするリマップ（例：`M-c = "C-c"`）に一致すると、残りの段階はすべてスキップされます。

1. グローバルの `def`
2. グローバルの `remaps`
3. グローバルの `taps` / `tap-dance`
4. レイヤーの `def`
5. レイヤーの `remaps`
6. レイヤーの `taps` / `tap-dance`

```toml
[src]
def = '1 2 3'
[global]
def = 'a _ _'
remaps = { a = '2' }
[layer]
def = 'x y z'
remaps = { y = '0' }
```

この設定では、`1` は `0` にリマップされます。

- グローバルの `def` で `1` → `a`。
- グローバルの `remaps` で `a` → `2`。
- レイヤーの `def` で `2` → `y`。
- レイヤーの `remaps` で `y` → `0`。

[/tests/remaps-flow.toml](/tests/remaps-flow.toml) も参照してください。

## meta

`[meta]` は DvorakZ 自体のための特別なテーブルです。

### 既定値

`default` は既定のレイヤー名です。

```
[meta]
default = "default-layer"
```

レイヤーの定義が 0 個または 1 個の場合、`default` は省略できます。レイヤーを 1 個だけ定義して `default` を省略すると、そのレイヤーが既定になります。

## src

ソースレイヤーを定義します。

### def

`[src].def` は、グローバルおよびレイヤーの `def` に対する入力キーを定義します。

```
[src]
def = '1 2 3'
[layer]
def = 'a b c'
```

`[global]` とすべてのレイヤーで `def` を省略する場合、`[src]` を省略できます。[`[src]` と `def` を省略した最小設定](#minimal-config-without-src-or-def)を参照してください。

## グローバル

`[global]` はレイヤーから独立した仕組みです。レイヤーと同じ設定項目（`def`、`remaps`、`taps`、`tap-dance`、`actions` など）を持ち、レイヤーから独立して動作するため、すべてのレイヤーに影響します。

設定については[レイヤー](#layers)を参照してください。

グローバル設定の動作の詳細については[解決の流れ](#resolve-flow)を参照してください。

<a id="layers"></a>

## レイヤー

レイヤーは `[layer-name]` テーブルで定義できます。

レイヤーが不要な場合は省略できます。レイヤーを一つも定義しない場合は、グローバル設定だけが使用されます。

### def

`def` は `src` の `def` に対するリマップ定義です。各項目には、リマップ先のキー、プレースホルダー `_`、`@action-name` 参照、または[インラインアクション](#inline-actions)を指定できます。

```toml
[src]
def = '1 2 3'
[layer]
def = 'a b c'
```

`def` が定義されていなければ、`def` の段階はスキップされます。

### remaps

`remaps` はリマップを定義するもう一つの方法です。単純なキーと値のテーブルで、キーはリマップ元のキー、値はリマップ先のキーまたはアクションです。

```
[layer]
remaps = { a = 'b', c = 'd' }
```

#### 修飾キー付き

`remaps` はリマップ元とリマップ先の両方で修飾キーの組み合わせをサポートします。一つ以上の修飾キー接頭辞と主キーを `-` または `+` で連結します（大文字と小文字は区別しません）。

| 修飾キー | 略称 | キー名 | 左右 |
| ----------- | ----- | --------- | ---- |
| Ctrl        | `C`   | `ctrl` | 左または右（リマップ先では左） |
| 左 Ctrl   | `LC`  | `lctl`, `lctrl`, `leftctrl` | 左 |
| 右 Ctrl  | `RC`  | `rctl`, `rctrl`, `rightctrl` | 右 |
| Shift       | `S`   | `shift` | 左または右（リマップ先では左） |
| 左 Shift  | `LS`  | `lsft`, `lshift`, `leftshift` | 左 |
| 右 Shift | `RS`  | `rsft`, `rshift`, `rightshift` | 右 |
| Alt         | `M`   | `alt` | 左または右（リマップ先では左） |
| 左 Alt    | `LM`  | `lalt`, `leftalt` | 左 |
| 右 Alt   | `RM`  | `ralt`, `rightalt` | 右 |
| Win         | `W`   | `win`, `windows`, `super`, `meta`, `met` | 左または右（リマップ先では左） |
| 左 Win    | `LW`  | `lmet`, `lwin`, `leftwin` | 左 |
| 右 Win   | `RW`  | `rmet`, `rwin`, `rightwin` | 右 |

消費された修飾キーは、リマップされた出力の送信中に一時的に解放されます（リマップ先でもその修飾キーを押す場合を除きます）。トリガーキーが離されると復元されます。

```toml
[global.remaps]
C-a = "home"
C-S-b = "end"
M-c = "C-c"
"ctrl+1" = "@to-layer1"
```

[/examples/remaps-with-modifiers.toml](/examples/remaps-with-modifiers.toml) も参照してください。

実行時の詳細は [/docs/internal/remaps-with-modifiers.md](/docs/internal/remaps-with-modifiers.md) を参照してください。

#### 大文字

`remaps` は大文字をサポートします。大文字をリマップ元とリマップ先の両方のキーとして使用できます。

```toml
[global.remaps]
A = "B"
```

### キー名

英字キーの名前（`a` から `z`）は大文字と小文字を区別します。
その他のキー名は大文字と小文字を区別しません。たとえば、`esc` と `Esc` は同じキーを指します。

大文字（`A` から `Z`）は `Shift` と対応する小文字を組み合わせたキーを意味するため、`A` は `S-a` と同じです。
大文字は `[global].def`、`[<layer>].def`、`remaps`、[`keys`](#keys)、[`send-keys`](#send-keys) で使用できます。
`[src].def` は物理キーを定義するため、小文字のみを受け付けます。

`remaps` では、大文字は修飾キーの接頭辞と組み合わせられます。`C-A` は `C-S-a` と同じで、`S-A`、`LS-A`、`RS-A` は指定された側の `Shift`（`S-a`、`LS-a`、`RS-a`）を維持します。
`A` と `S-a` のようなリマップ元は同じ組み合わせを指すため、両方を定義すると重複になります。

```toml
[src]
def = "a b c"
[layer-caps]
def = "A B C"
[layer-caps.remaps]
x = "X"
y = "Y"
z = "Z"
```

[/examples/capital-letters.toml](/examples/capital-letters.toml) も参照してください。

### マルチタップ

`taps` は、タイムアウト内に入力された 2 個以上のスペース区切りのキー（または修飾キーの組み合わせ）の並びを、キーやアクションに割り当てます。
ルールは `[global.taps]` または `[<layer>.taps]` に定義します。

```toml
[layer.taps]
"a a a" = "3"                                              # 既定値: mute = true, timeout = "200ms"
"j k" = "esc"
"b b b" = { to = "3", mute = true }                        # b b b -> 3
"c c c" = { to = "3", mute = false, timeout = "300ms" }    # c c c -> c c 3
"C-x C-s" = { to = "@save", timeout = "500ms" }
```

- `to`（オプションテーブルでは必須）: 出力先のキー、修飾キーの組み合わせ、`@action`、またはインラインアクション（`remaps` と同じ構文）。
- `mute`（既定値 `true`）: シーケンスが完了するかタイムアウトまたは割り込みが起きるまで先頭のキー出力を保留します。`false` の場合、先頭のキーは即座に出力され、最後のタップのみが `to` を実行します。
- `timeout`（既定値 `"200ms"`）: 連続するタップ間の最大押下間隔（press-to-press、`d > 0`）。

[/examples/multi-tap.toml](/examples/multi-tap.toml) も参照してください。

実行時の詳細は [/docs/internal/multi-tap.md](/docs/internal/multi-tap.md) を参照してください。

### タップダンス

`tap-dance` は、タイムアウト内の 2 回以上のタップに対して、タップごとに 1 つの出力先を実行します。
ルールは `[global.tap-dance]` または `[<layer>.tap-dance]` に定義します。

```toml
[layer.tap-dance]
a = ["x", "y", "z"]                                               # a -> x, a a -> x y, a a a -> x y z
"1 2 3" = ["x", "y", "z"]                                         # 1 -> x, 1 2 -> x y, 1 2 3 -> x y z
"q w e" = { to = ["@act1", "@act2", "@act3"], timeout = "300ms" }
"C-a" = ["_", "C-b", { send-keys = "c d" }]
```

- キー: 単一のキー／修飾キーの組み合わせ（配列の長さと同じ回数に展開）、または同じ長さのスペース区切りのキー／修飾キーの組み合わせ。同じステージの `taps` や他の `tap-dance` と先頭のキーは共有できません。
- `to`（オプションテーブルでは必須）: 2 個以上の出力先の配列（`remaps` と同じ構文）。
- `timeout`（既定値 `"200ms"`）: 連続するタップ間の最大押下間隔（`d > 0`）。

[/examples/tap-dance.toml](/examples/tap-dance.toml) も参照してください。

実行時の詳細は [/docs/internal/tap-dance.md](/docs/internal/tap-dance.md) を参照してください。

<a id="base-layer-and-layer-stack"></a>

### ベースレイヤーとレイヤースタック

レイヤーは**ベースレイヤー**と**レイヤースタック**に分けられます。ベースレイヤーは常に有効で、レイヤースタックは既定では空です。ベースレイヤーは [`layer-switch`](#layer-switch) で切り替えられ、レイヤースタックは [`layer-toggle`](#layer-toggle) で変更できます。

[`layer-toggle`](#layer-toggle) は**レイヤースタック**にレイヤーを追加したり取り除いたりします。スタックの最上位のレイヤーが有効になり、そのマッピングがリマップに使用されます。スタックが空の場合はベースレイヤーが有効になります。

**レイヤースタック**には、押された [`layer-toggle`](#layer-toggle) キーごとに一時的な項目が一つ保持されます。トグルキーを押すと項目がスタックの最上位に追加されます。同じキーがリピートされると、既存の項目が最上位に移動します。トグルキーを離すと、その項目がスタック内のどの位置からでも取り除かれます。

最上位の項目が、レイヤー固有のマッピングを提供するレイヤーを決めます。スタックが空の場合はベースレイヤーがそのマッピングを提供します。たとえば、`layer1` がベースのとき、`layer2`、`layer3` の順にトグルを押すと `layer3` が有効になります。ベースを `layer4` に切り替えて `layer2` のトグルを離しても、`layer3` が有効なままです。最後のトグルを離すと `layer4` が有効になります。

[/examples/base-layer-and-layer-stack.toml](/examples/base-layer-and-layer-stack.toml) も参照してください。

## アクション

### ユーザー定義アクション

名前付きアクションを `[global.actions]` または `[layer.actions]` で定義し、`def`、`remaps`、または[複数アクション](#multi)で `@action-name` として参照します。

```toml
[src]
def = '1 2 3'
[global]
remaps = { 0 = '@global-action' }
[layer1]
remaps = { a = '@layer-action' }
def = '@layer-action @global-action _'
[global.actions]
global-action = { send-keys = '1' }
[layer1.actions]
layer-action = { send-keys = 'b' }
```

<a id="inline-actions"></a>

### インラインアクション

`actions` に名前付きの項目を定義せずに、`[global.remaps]`、`[<layer>.remaps]`、`[global].def`、`[<layer>].def` にアクションを直接記述することもできます。

- `remaps` と配列形式の `def`（`def = [...]`）では、インラインテーブル、[複数アクション](#multi)の配列、アクション文字列の[短縮形](#shorthand)（`'noop'`、`'passthrough'`、`'pause'`、`'resume'`、`'exit'`、`'_'`、`'100ms'` のような正の時間、`'ctrl c'` のような空白区切りの複数キー文字列）が使えます。
- 文字列形式の `def`（`def = '...'`）では、単一トークンの短縮形（`'noop'`、`'passthrough'`、`'pause'`、`'resume'`、`'exit'`、正の時間）が使えます。
- 単一キーの文字列（例：`'b'`）は通常のキーリマップとして扱われます。`remaps` 内の修飾キーの組み合わせ（例：`'C-c'`）も、組み合わせのリマップとして扱われます。

`def` のトップレベルにある `'_'` は、キーを次の段階に渡すプレースホルダーです。[`passthrough`](#passthrough) アクションを `def` に直接記述するには、`'passthrough'`、`{ passthrough = [] }`、または `{ _ = [] }` を使用します（複数アクションの配列内の `'_'` は引き続き `passthrough` を意味します）。

インラインの複数アクション内の `@action-name` 参照には、それを含むテーブルの[検索](#lookup)規則が適用されます。インラインアクションに一致すると、その後のリマップ段階はすべてスキップされます。

```toml
[meta]
default = 'nav'

[src]
def = '1 2 3'

[global.actions]
shared = { send-keys = 'g' }

[global.remaps]
0 = { send-keys = '1' }
1 = 'noop'
2 = 'ctrl c'

[nav]
def = [
    { send-keys = 'x' },
    '_',
    [{ layer-toggle = 'nav' }, '_'],
]

[nav.remaps]
a = [{ send-keys = 'x' }, '10ms', '@shared']
b = [{ layer-toggle = 'nav' }, '_']
```

[/tests/inline-actions.toml](/tests/inline-actions.toml) と [/tests/def-inline-actions.toml](/tests/def-inline-actions.toml) も参照してください。

<a id="lookup"></a>

### 検索

アクション参照（`@action-name`）は宣言された場所に従って解決されます。有効なレイヤーやレイヤースタックなどの実行時の状態は検索に影響しません。

- `[global]`（`def`、`remaps`、`taps`、`tap-dance`、`actions`）では、`[global.actions]` だけを検索します。
- レイヤー（`def`、`remaps`、`taps`、`tap-dance`、`actions`）では、そのレイヤーの `actions` を先に検索し、次に `[global.actions]` を検索します。

レイヤーと `[global]` に同じ名前のアクションがある場合、そのレイヤーで宣言された参照にはレイヤー側のアクションが優先されます。他のレイヤーで定義されたアクションは検索されません。

```toml
[global]
remaps = { 0 = '@act' }
[layer1]
remaps = { a = '@act', b = '@act0' }
[global.actions]
act0 = { send-keys = '0' }
act = { send-keys = '1' }
[layer1.actions]
act = { send-keys = 'b' }
```

`layer1` が有効な場合の動作は次のとおりです。

- `0` は `1` を送信します。`0 = '@act'` が宣言されている `[global]` では、`[global.actions]` だけが検索されるためです。
- `a` は `b` を送信します。`a = '@act'` が宣言されている `[layer1]` では、`[layer1.actions]` が `[global.actions]` より優先されるためです。
- `b` は `0` を送信します。`act0` が `[layer1.actions]` に存在せず、`[global.actions]` が検索されるためです。

[/tests/action-lookup.toml](/tests/action-lookup.toml) も参照してください。

### 構文

アクションは次の構文で定義します。

```toml
{ action = ["arg1", "arg2", ...] } # 完全な形式
{ action = "arg" }                 # 引数が一つの場合の短縮形
"action"                           # 引数がない場合の短縮形
[step1, step2, ...]                # 複数アクション
```

<a id="shorthand"></a>

#### 短縮形

##### 引数が一つの場合と引数がない場合

- *引数が一つの場合*。 `{ action = "arg" }` は `{ action = ["arg"] }` の短縮形です。
- *引数がない場合*。`noop`、`passthrough`、`pause`、`resume`、`exit`、`_`、`@layer-action` は `{ action = [] }` の代わりに名前の文字列で記述できます。

```toml
[global.actions]
single = { send-keys = ["a b c"] }
single-shorthand = { send-keys = "a b c" }
zero = { noop = [] }
zero-shorthand = "noop"
alias = "@single"
```

##### キーの短縮形

[`keys`](#keys) アクションはキー名の文字列として直接記述できます。

```toml
[global.actions]
abc = 'a b c'
explicit = { keys = ['a', 'b', 'c'] }
```

##### 遅延の短縮形

[`delay`](#delay) アクションは正の時間を表す文字列として直接記述できます（`'100ms'`、`'1s'`、`'1.5s'` などの Go の時間指定の構文を使います）。

```toml
[global.actions]
wait = '100ms'
explicit = { delay = ['100ms'] }
seq = [{ send-keys = 'a' }, '10ms', { send-keys = 'b' }]
```

<a id="multi"></a>

#### 複数アクション

複数のアクションを順番に実行するには配列を使います。各要素にはインラインのアクションテーブル、スコープ内の `@action-name` 参照、または [`keys`](#keys) や [`delay`](#delay) のような短縮形を指定できます。


```toml
[main.actions]
ab = [{ send-keys = "a" }, { send-keys = "b" }]
abcd = ["@ab", { send-keys = "c d" }]
copy-and-nav = ["ctrl c", { layer-switch = "nav" }]
```

```toml
[global.actions]
toggle-and-send = [{ layer-toggle = "layer" }, '_']
```

制限事項

- 複数アクション内のレイヤー切り替えとトグルは、すべてのキー出力が成功した後に反映されます。
- 複数アクションは参照から最大 4,096 ステップまで展開できます（同じ参照も出現するたびに数えます）。
- 設定全体で、参照されるステップとその個々のキーは共通の上限である 65,536 に算入されます。

[/examples/multi.toml](/examples/multi.toml) も参照してください。

<a id="pause--resume--exit"></a>

### 一時停止 / 再開 / 終了

[`pause`](#pause)、[`resume`](#resume)、[`exit`](#exit) で DvorakZ を制御します。

```toml
[global.remaps]
'C-S-p' = 'pause'
'C-S-r' = 'resume'
'C-S-q' = 'exit'
```

一時停止中、DvorakZ は通常の入力をそのまま通します。`[global.remaps]` にある単独の `pause`、`resume`、`exit` アクションを、物理キーと修飾キーに照合します。これらの割り当てはインラインで記述するか、`[global.actions]` の名前付きアクションを参照できます。一致する制御用の割り当てには、キーの組み合わせの通常の優先順位が適用されます。どのレイヤーからでも再開できるように、一時停止する前に単独のグローバル `resume` の割り当てを設定します。

[/examples/pause-resume-exit.toml](/examples/pause-resume-exit.toml) も参照してください。

### 定義済みアクション

#### noop

何もしません。キーを無効にするのに使えます。

```toml
[global]
remaps = { a = '@disable-key' }
[global.actions]
disable-key = 'noop' # または { noop = [] }
```

#### keys

`remaps` と同様に、一つ以上のキーを押して保持します。空白区切りの文字列またはキー名の配列を受け取ります。

複数のキーを指定した場合、トリガーを押すとすべてのキーを順に押して保持し、自動リピートではすべてのキーを順にリピートし、トリガーを離すと逆順で解放します。

```toml
[global.actions]
copy = 'ctrl c'                            # ctrl:down c:down c:up ctrl:up
abc = { keys = 'a b c' }                   # a:down b:down c:down c:up b:up a:up
hyper = { keys = ['ctrl', 'shift', 'alt'] }
```

[/examples/keys.toml](/examples/keys.toml) も参照してください。

#### send-keys

修飾キーを含め、各キーを順に押して離します。空白区切りの文字列またはキー名の配列を受け取ります。キーの組み合わせを押し続ける場合は [`keys`](#keys) を使用します。

```toml
[global.actions]
send-abc1 = { send-keys = 'a b c' }
send-abc2 = { send-keys = ['a', 'b', 'c'] }
modifier = { send-keys = ['ctrl', 'c'] } # ctrl:down ctrl:up c:down c:up
```

トリガーキーを押している間は、キーを離すまでシーケンスを繰り返します。

```toml
[global.actions]
abc = { send-keys = "a b c" }
[global.remaps]
a = "@abc"

# `a` を押し続けると、離すまで `a:down a:up b:down b:up c:down c:up a:down a:up ...` が送信されます。
```

#### passthrough

前の段階で適用されたリマップを含め、現在のキーを維持し、後続の段階をすべてスキップします。`_` は `passthrough` の別名です。どちらの名前でも、引数がない場合の文字列の短縮形を使用できます。

```toml
[global.actions]
pass1 = { passthrough = [] }
pass2 = { _ = [] }
pass3 = 'passthrough'
pass4 = '_'
```

複数アクションには、アクション参照から展開されたものを含め、`passthrough` ステップを最大一つ含められます。タップはそのステップで現在のキーを出力し、物理的な押下は物理的に離されるまでキーを保持し、リピートは同じステップでそのキーのリピートを出力します。

```toml
[global.actions]
keep-and-send = ['_', { send-keys = 'a b c' }]

[global.remaps]
0 = '@keep-and-send'
```

#### layer-switch

テーブル名でベースレイヤーを切り替えます。`layer-toggle` キーが押されている間は、優先順位が最も高いトグルが有効なままです。最後のトグルキーを離すと、新しいベースレイヤーが有効になります。

```toml
[global.actions]
switch-to-layer1 = { layer-switch = ['layer1'] }
switch-to-layer2 = { layer-switch = ['layer2'] }
switch-to-layer3 = { layer-switch = 'layer3' } # 引数が一つの場合の短縮形
```

#### layer-toggle

トリガーキーを押している間、テーブル名で指定されたレイヤーを[レイヤースタック](#base-layer-and-layer-stack)に追加します。

```toml
[global.actions]
toggle-layer = { layer-toggle = "layer" } # トリガーキーを押している間、レイヤーを切り替えます。
```

[/examples/layer-toggle.toml](/examples/layer-toggle.toml) も参照してください。

#### delay

複数アクションで次のステップに進む前に、実行を一時停止します。`delay` は Go の `time.ParseDuration` で解析される正の時間の文字列を一つ取ります（対応単位は `ns`、`us` / `µs`、`ms`、`s`、`m`、`h`。`'100ms'` や `'1.5s'` など、`0` より大きい値を指定します）。`{ delay = ['100ms'] }`、`{ delay = '100ms' }`、または文字列の短縮形 `'100ms'` と書けます。

```toml
[global.actions]
wait = '100ms'
with-delay = [{ send-keys = 'a' }, { delay = ['100ms'] }, { send-keys = 'b' }]
shorthand = [{ send-keys = 'c' }, '10ms', { send-keys = 'd' }]
```

[/examples/delay.toml](/examples/delay.toml) も参照してください。

#### pause

再開されるまでリマップを一時停止します。引数はなく、`'pause'` または `{ pause = [] }` と書けます。一時停止中に再度押しても、一時停止は続きます。

一時停止すると、新たなキー押下のリマップが止まり、押し続けているリマップ済みキーのリピートが抑制されます。実行中の複数アクションは、ステップの一つが `pause` の場合も、残りのステップと遅延の実行を続けます。押されているキーと一時レイヤーには、通常の解放時の動作が適用されます。

詳細は[一時停止 / 再開 / 終了](#pause--resume--exit)を参照してください。

#### resume

新しいキー押下に対するリマップを再開します。引数はなく、`'resume'` または `{ resume = [] }` と書けます。すでに押されているキーは、解放されるまで押下時の処理に従います。実行中の複数アクションの `resume` ステップは、シーケンスが続く前にリマップを再び有効にします。リマップがすでに有効であれば、状態は変わりません。

詳細は[一時停止 / 再開 / 終了](#pause--resume--exit)を参照してください。

#### exit

DvorakZ を終了ステータス 0 で直ちに終了します。

```toml
[global.remaps]
'C-S-q' = 'exit'
```

詳細は[一時停止 / 再開 / 終了](#pause--resume--exit)を参照してください。

## ヒント

### 1 回限りのレイヤー

[複数アクション](#multi)でキー出力のステップと [`layer-switch`](#layer-switch) を組み合わせると、1 回押した後に自動でベースレイヤーに戻ります。

```toml
[meta]
default = 'symbols'

[base]

[symbols.actions]
send-one = [{ send-keys = '1' }, { layer-switch = 'base' }]
copy = ['ctrl c', { layer-switch = 'base' }]

[symbols.remaps]
a = '@send-one'
c = '@copy'
```

実行可能な例は [/examples/tips/one-shot-layer.toml](/examples/tips/one-shot-layer.toml) を参照してください。

[/tests/multi-action.toml](/tests/multi-action.toml) も参照してください。

### レイヤーのトグル中もキーの動作を維持する

複数アクションで [`layer-toggle`](#layer-toggle) と `_`（[`passthrough`](#passthrough)）を組み合わせると、トリガーキーの通常の動作を維持しながら、キーを押している間はレイヤーを有効にできます。

```toml
[meta]
default = 'base'

[base]

[nav]

[global.actions]
nav-while-held = [{ layer-toggle = 'nav' }, '_']

[global.remaps]
# 左 Ctrl の通常の動作を維持しつつ、押している間は `nav` を有効にします。
lctl = '@nav-while-held'
```

実行可能な例は [/examples/tips/toggle-layer-with-passthrough.toml](/examples/tips/toggle-layer-with-passthrough.toml) を参照してください。

[/tests/layer-toggle-multi.toml](/tests/layer-toggle-multi.toml) も参照してください。

### キーを確定して後続の段階をスキップする

[`passthrough`](#passthrough) は残りの段階をすべてスキップするため、早い段階（`[global.remaps]` や `[<layer>].def` など）で使うと、後続の段階でキーがリマップされるのを防げます。

```toml
[global.actions]
keep-key = 'passthrough'

[global.remaps]
# レイヤーがリマップしていても、すべてのレイヤーで `esc` を変更せずに保持します。
esc = '@keep-key'
# グローバルで `a` を `b` にリマップし、下の `[layer].def` で `b` に確定します。
a = 'b'

[src]
def = 'a b'

[layer]
def = ['_', '@keep-key'] # `b` は `[layer.remaps]` をスキップします。
remaps = { esc = 'x', b = 'y' }
```

実行可能な例は [/examples/tips/skip-later-stages.toml](/examples/tips/skip-later-stages.toml) を参照してください。

[/tests/passthrough-stages.toml](/tests/passthrough-stages.toml) も参照してください。

### OS に出力しない専用の修飾キートリガー

修飾キーを [`noop`](#noop)（または `layer-toggle` などの出力を伴わないアクション）に割り当てると、修飾キーの組み合わせは内部で照合しつつ、その修飾キーが OS に送信されるのを抑制できます。

```toml
[global.actions]
block = 'noop'

[global.remaps]
# 右 Alt を OS に送信せず、`RM-*` の組み合わせのトリガー専用にします。
ralt = '@block'
RM-h = 'left'
RM-j = 'down'
RM-k = 'up'
RM-l = 'right'
```

実行可能な例は [/examples/tips/dedicated-modifier.toml](/examples/tips/dedicated-modifier.toml) を参照してください。

[/docs/internal/remaps-with-modifiers.md](/docs/internal/remaps-with-modifiers.md) も参照してください。

### 遅延付きマクロと押し続けてから有効になるレイヤートグル

複数アクション内で [`delay`](#delay) を使うと、`send-keys` のシーケンス間で一時停止できます。あるいは [`layer-toggle`](#layer-toggle) の前に遅延を入れると、遅延時間を超えてキーを押し続けた場合にのみレイヤーが有効になります（早く離すとトグルはスキップされます）。

```toml
[meta]
default = 'base'

[base]

[nav]

[global.actions]
quit = [{ send-keys = 'esc' }, '50ms', { send-keys = 'w q ret' }]
nav-after-hold = ['200ms', { layer-toggle = 'nav' }]

[global.remaps]
# アプリケーションが応答する間、キーシーケンス間で一時停止します。
f13 = '@quit'
# 200ms 以上押し続けた場合にのみ `nav` を有効にします。
f14 = '@nav-after-hold'
```

実行可能な例は [/examples/tips/delayed-actions.toml](/examples/tips/delayed-actions.toml) を参照してください。

[/tests/delay-basic.toml](/tests/delay-basic.toml) と [/tests/delay-keys-and-layers.toml](/tests/delay-keys-and-layers.toml) も参照してください。

### 左右を指定した修飾キーの上書き

修飾キーの組み合わせは、より具体的な割り当てから照合されます（まず修飾キーの数が多いもの、次に左右を指定したものが優先）。そのため、一般的な規則と左右を指定した上書きを併用できます。

```toml
[global.remaps]
C-a = 'home'  # 左右どちらの Ctrl + a にも一致します。
RC-a = 'end'  # 右 Ctrl + a ではこちらが優先されます。
```

実行可能な例は [/examples/tips/side-specific-modifiers.toml](/examples/tips/side-specific-modifiers.toml) を参照してください。

<a id="minimal-config-without-src-or-def"></a>

### `[src]` と `def` を省略した最小設定

レイアウト全体が不要で、特定のリマップや修飾キーのショートカットだけが必要なら、`[src]` と `def` を省略して `remaps` だけを定義します。

```toml
[global.remaps]
caps = 'ctrl'
C-a = 'home'
C-e = 'end'
```

実行可能な例は [/examples/tips/minimal-config.toml](/examples/tips/minimal-config.toml) を参照してください。

[/examples/no-def.toml](/examples/no-def.toml) も参照してください。

### モジュール化された設定とマシンごとの上書き

[`include`](#include) を使って共有のレイアウトとキー割り当てを別々のファイルに分け、ルートファイルで個々の割り当てを上書きまたはリセットします。マージ結果を確認するには `dvorakz --print-config` を実行します。

```toml
include = ["base-dvorak.toml", "emacs-nav.toml"]

[global.actions]
keep-caps = "passthrough"

# このマシンでは一つの割り当てを上書きし、そのまま通します。
[global.remaps]
caps = '@keep-caps'
```

実行可能な例は [/examples/tips/modular-config.toml](/examples/tips/modular-config.toml) を参照してください。
