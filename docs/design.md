# mygo-screenshot 设计文档

## 定位

给 MyGo 应用用的零 cgo 截屏插件：截显示器、截区域、截窗口，返回 `*image.RGBA`。
MyGo 核心没有截屏能力；Go 圈现成的 kbinani/screenshot 在 macOS 上要 cgo，
跟 MyGo 的零 cgo 理念冲突。本插件三平台都零 cgo：
Windows / Linux 纯 Go 直调系统 API；macOS 纯 Go 用 purego 调 CoreGraphics，
用 purego/objc 调 ScreenCaptureKit（跟 MyGo 自己的 darwin 后端一条路），
没有预编译原生小库。

## 失败清单（先想清楚什么会坏）

1. macOS 没给屏幕录制权限时，系统不报错，只给一张只有壁纸的图。
   → 截之前先 `CGPreflightScreenCaptureAccess` 检查，没权限返回 `ErrNoPermission`，绝不给假图。
2. macOS ad-hoc 签名的应用授权不稳（按代码哈希记，重新编译就失效）。
   → 这是宿主应用的签名问题，插件只负责如实报错 + 文档写清。
3. Windows 在安全桌面（UAC 弹窗、锁屏）上 BitBlt 会失败。
   → 返回带上下文的错误，不给空图。
4. Windows 进程没声明 DPI 感知时，系统给的是虚拟化坐标，截出来尺寸对不上。
   → 文档写清：应用要自己声明 Per-Monitor DPI 感知；插件按物理像素截。
5. Linux 无头环境（没有 X 服务器）连不上。
   → 返回错误，不 panic。
6. Wayland 下 portal 弹窗被用户拒绝或超时。
   → 拒绝映射为 `ErrNoPermission`，超时/其它错误带上下文返回。
7. 超大区域分配内存可能 panic（image.RGBA 分配失败）。
   → 先校验尺寸：宽高必须 >0，且单边不超过 32768；分配用 recover 兜底转错误。
8. 多显示器坐标：macOS 显示器原点在左下、可能有负坐标，拼图偏移算错会错位。
   → 坐标换算抽成纯函数，单元测试覆盖负坐标、多屏拼接。
9. macOS 框架或符号加载失败（系统版本太旧、符号不存在）。
   → 返回明确错误，不崩；旧版 CG 截屏符号只在能解析到时才注册（RegisterLibFunc
   对缺失符号会 panic，必须先 Dlsym 检查）。
10. 截屏不包含鼠标指针（三个平台默认都不带）。
    → 文档写清；v1 不做指针合成。

## 决策清单

1. 返回类型用标准库 `*image.RGBA`，不自造图片类型；编码 PNG/JPEG 由调用方决定。
2. 坐标系：虚拟桌面，左上原点，Y 向下，单位是物理像素（跟 Windows / kbinani 一致）。
   macOS 内部做原点换算，对外统一。
3. Windows 用 GDI（BitBlt + GetDIBits，带 CAPTUREBLT 截分层窗口），v1 不做 DXGI。
4. Linux 用 X11（jezek/xgb，纯 Go）+ Xinerama 拿多屏边界；
   Wayland 走 xdg-desktop-portal（godbus）：只能整屏截，CaptureRect 截完再裁，
   CaptureWindow 在 Wayland 上返回 ErrUnsupported。
5. macOS 纯 Go 实现，不用预编译小库：
   - 权限、显示器枚举走 CoreGraphics 的纯 C 函数，purego 直调
     （CGPreflightScreenCaptureAccess、CGGetActiveDisplayList 等）。
   - 截屏路径：macOS 14+ 走 ScreenCaptureKit（SCScreenshotManager）；
     SCK 的 completion handler 是 ObjC block，用 purego/objc 的 NewBlock
     把 Go 函数变成 block，channel 转同步（15 秒超时，超时不释放 block 防崩）。
     macOS 13 走旧 CoreGraphics 接口（CGDisplayCreateImage /
     CGWindowListCreateImage），运行时解析符号（旧接口在 15 SDK 头文件里已
     obsolete，但运行时符号在 13 上存在；14+ 不调用）。
   - 像素转换：统一画进 sRGB 位图上下文再读出，P3 等广色域显示器的像素
     转成 sRGB，不把显示器色域值漏进 image.RGBA；SCK 配置也要求 sRGB 输出。
   - 这样没有手写 C ABI、没有来历不明的二进制，`go run` 和打包后的 App
     都不需要找库文件（egoist 在 mygo#2598 的评审意见）。
6. 权限 API：`Permission() bool`、`RequestPermission() error`。
   Windows / X11 恒为 true；macOS 走 TCC；Wayland 每次截屏都走 portal 授权，
   Permission() 返回 true（无法预查），拒绝时截屏返回 ErrNoPermission。
7. 错误一律 `fmt.Errorf("...: %w", err)` 带上下文，不吞错误。
8. 所有公开函数并发安全；darwin 的框架加载用 sync.Once，其它平台无共享状态。
   Wayland portal 的 handle_token 每次请求唯一（进程号 + 原子计数），
   并发截屏不共用请求路径。
9. 线程：截屏调用会阻塞（macOS 最长约 15 秒、Wayland portal 约 60 秒），
   MyGo 的绑定方法在主线程跑，文档写明要在 goroutine 里调。
9. v1 不做：区域框选 UI（留给应用自己画）、鼠标指针合成、录屏、HDR。
   已知限制：macOS 混合缩放多屏（Retina + 非 Retina 混搭）时，
   显示器像素原点按各自缩放换算，可能有偏移；单屏和同缩放多屏精确。
10. 测试策略：坐标换算和尺寸校验写单元测试（全平台跑）；
    Linux X11 写集成测试，在 Xvfb 下真截一张图验证尺寸和像素；
    Windows / macOS 靠 CI 编译 + vet，运行时验证标注未验证，由使用者真机确认。
11. MyGo 原生接口：除 kbinani 兼容的索引/ID 接口外，提供
    `CaptureDisplayMygo(mygo.Display)` 和 `CaptureWindowMygo(*mygo.Window)`
    （egoist 在 mygo#2598 的建议）。三平台的 ID 语义：macOS 的 Display.ID
    是 CGDirectDisplayID、Windows 是 HMONITOR、Linux 按 Bounds×ScaleFactor
    换算；Window 的 NativeHandle 分别是 NSWindow*（取 windowNumber 得
    CGWindowID）、HWND、GtkWindow*（经 gdk_x11_window_get_xid 取 XID）。

## API

```go
func NumDisplays() int
func DisplayBounds(i int) image.Rectangle
func CaptureDisplay(i int) (*image.RGBA, error)
func CaptureRect(r image.Rectangle) (*image.RGBA, error)
func CaptureWindow(id uintptr) (*image.RGBA, error)
func CaptureDisplayMygo(d mygo.Display) (*image.RGBA, error)
func CaptureWindowMygo(w *mygo.Window) (*image.RGBA, error)
func Permission() bool
func RequestPermission() error

var ErrNoPermission
var ErrUnsupported
```
