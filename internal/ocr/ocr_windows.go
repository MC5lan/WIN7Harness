//go:build windows

package ocr

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	xdraw "golang.org/x/image/draw"
)

// ONNX Runtime C API（固定 1.14.1 / ORT_API_VERSION=14）函数槽位。
const (
	ortAPIVersion     = 14
	ortLoggingError   = 3
	ortTensorFloat    = 1
	ortArenaAllocator = 0
	ortMemTypeDefault = 0

	slotGetErrorMessage        = 2
	slotCreateEnv              = 3
	slotCreateSessionFromArray = 8
	slotRun                    = 9
	slotCreateSessionOptions   = 10
	slotSetGraphOptimization   = 23
	slotSetIntraOpThreads      = 24
	slotSessionGetInputCount   = 30
	slotSessionGetOutputCount  = 31
	slotSessionGetInputName    = 36
	slotSessionGetOutputName   = 37
	slotCreateTensor           = 49
	slotGetTensorMutableData   = 51
	slotGetDimensionsCount     = 61
	slotGetDimensions          = 62
	slotGetShapeElementCount   = 64
	slotGetTensorTypeAndShape  = 65
	slotCreateCpuMemoryInfo    = 69
	slotGetDefaultAllocator    = 78
	slotReleaseEnv             = 92
	slotReleaseStatus          = 93
	slotReleaseMemoryInfo      = 94
	slotReleaseSession         = 95
	slotReleaseValue           = 96
	slotReleaseTensorShapeInfo = 99
	slotReleaseSessionOptions  = 100
)

const (
	ocrMaxBoxes     = 60
	ocrDetMinSide   = 736
	ocrDetMaxSide   = 1600
	ocrDetThresh    = 0.3
	ocrMinBoxArea   = 60
	ocrMinBoxHeight = 6
	ocrMinTextConf  = 0.5
)

var (
	detMean = [3]float32{0.485, 0.456, 0.406} // BGR 通道序
	detStd  = [3]float32{0.229, 0.224, 0.225}
	recMean = [3]float32{0.5, 0.5, 0.5}
	recStd  = [3]float32{0.5, 0.5, 0.5}
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procLoadLibraryW     = kernel32.NewProc("LoadLibraryW")
	procGetProcAddress   = kernel32.NewProc("GetProcAddress")
	procSetDllDirectoryW = kernel32.NewProc("SetDllDirectoryW")
	ntdll                = syscall.NewLazyDLL("ntdll.dll")
	procRtlGetVersion    = ntdll.NewProc("RtlGetVersion")
	ocrMu                sync.Mutex
	ocrEngine            *engine
)

type engine struct {
	api       uintptr
	env       uintptr
	memInfo   uintptr
	allocator uintptr
	det       *ortSession
	rec       *ortSession
	keys      []string
	dir       string
}

type ortSession struct {
	sess    uintptr
	inName  uintptr
	outName uintptr
}

// assetFiles 检查目录是否为 restoria ai/ 布局。
func assetFiles(dir string) bool {
	for _, rel := range []string{
		filepath.Join("ocr", "ch_PP-OCRv3_det_infer.onnx"),
		filepath.Join("ocr", "ch_PP-OCRv3_rec_infer.onnx"),
		filepath.Join("ocr", "keys.txt"),
	} {
		if st, err := os.Stat(filepath.Join(dir, rel)); err != nil || st.IsDir() {
			return false
		}
	}
	for _, rel := range []string{"onnxruntime.dll", filepath.Join("win7", "onnxruntime.dll")} {
		if st, err := os.Stat(filepath.Join(dir, rel)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

func findAssetDir() (string, error) {
	var candidates []string
	add := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		for _, old := range candidates {
			if strings.EqualFold(old, p) {
				return
			}
		}
		candidates = append(candidates, p)
	}
	if env := strings.TrimSpace(os.Getenv("WIN7H_OCR_DIR")); env != "" {
		add(env)
	}
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		add(filepath.Join(d, "ai"))
		add(filepath.Join(d, "ocr"))
		add(filepath.Join(d, "restoria", "ai"))
	}
	if wd, err := os.Getwd(); err == nil {
		add(filepath.Join(wd, "ai"))
		add(filepath.Join(wd, "third_party", "restoria", "ai"))
		add(filepath.Join(wd, "third_party", "ocr", "ai"))
		add(filepath.Join(wd, "third_party", "ocr"))
		dir := wd
		for i := 0; i < 4; i++ {
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
			add(filepath.Join(dir, "third_party", "ocr", "ai"))
			add(filepath.Join(dir, "third_party", "restoria", "ai"))
			add(filepath.Join(dir, "ai"))
		}
	}
	if home := strings.TrimSpace(os.Getenv("WIN7HARNESS_HOME")); home != "" {
		add(filepath.Join(home, "ai"))
		add(filepath.Join(home, "ocr"))
	}
	if appdata := strings.TrimSpace(os.Getenv("APPDATA")); appdata != "" {
		add(filepath.Join(appdata, "WIN7Harness", "ai"))
		add(filepath.Join(appdata, "WIN7Harness", "ocr"))
	}
	for _, d := range candidates {
		if assetFiles(d) {
			return d, nil
		}
	}
	return "", fmt.Errorf("未找到 OCR 资产（需要 restoria 的 ai/ 布局：onnxruntime.dll + ocr 模型与 keys.txt）；可设置 WIN7H_OCR_DIR 指向该目录")
}

// Probe 探测 OCR 资产是否就绪（不加载 ONNX Runtime）。
func Probe() Status {
	dir, err := findAssetDir()
	if err != nil {
		return Status{Reason: err.Error()}
	}
	return Status{Available: true, Dir: dir, Reason: "PP-OCRv3 det+rec 资产就绪"}
}

// Recognize 对图像执行 PP-OCRv3 文本检测+识别，返回按阅读顺序排列的文本行。
// 首次调用会懒加载 ONNX Runtime 与模型（约几十 MB 内存），全部调用串行执行。
func Recognize(img image.Image) ([]Line, error) {
	if img == nil || img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		return nil, errors.New("OCR 输入图像为空")
	}
	ocrMu.Lock()
	defer ocrMu.Unlock()
	if ocrEngine == nil {
		e, err := newEngine()
		if err != nil {
			return nil, err
		}
		ocrEngine = e
	}
	var rgba *image.RGBA
	if src, ok := img.(*image.RGBA); ok {
		rgba = src
	} else {
		b := img.Bounds()
		rgba = image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	}
	return ocrEngine.recognize(rgba)
}

func newEngine() (*engine, error) {
	dir, err := findAssetDir()
	if err != nil {
		return nil, err
	}
	e := &engine{dir: dir}
	if err := e.loadRuntime(dir); err != nil {
		return nil, err
	}
	if err := e.initEnv(); err != nil {
		return nil, err
	}
	if err := e.initMemory(); err != nil {
		e.releaseEnv()
		return nil, err
	}
	detPath := filepath.Join(dir, "ocr", "ch_PP-OCRv3_det_infer.onnx")
	recPath := filepath.Join(dir, "ocr", "ch_PP-OCRv3_rec_infer.onnx")
	if e.det, err = e.createSession(detPath); err != nil {
		e.releaseMemory()
		e.releaseEnv()
		return nil, err
	}
	if e.rec, err = e.createSession(recPath); err != nil {
		e.releaseSession(e.det)
		e.releaseMemory()
		e.releaseEnv()
		return nil, err
	}
	keysData, err := os.ReadFile(filepath.Join(dir, "ocr", "keys.txt"))
	if err != nil {
		e.releaseSession(e.det)
		e.releaseSession(e.rec)
		e.releaseMemory()
		e.releaseEnv()
		return nil, fmt.Errorf("读取 OCR 字典失败：%v", err)
	}
	text := strings.ReplaceAll(string(keysData), "\r\n", "\n")
	keys := strings.Split(text, "\n")
	for len(keys) > 0 && keys[len(keys)-1] == "" {
		keys = keys[:len(keys)-1]
	}
	if len(keys) < 100 {
		e.releaseSession(e.det)
		e.releaseSession(e.rec)
		e.releaseMemory()
		e.releaseEnv()
		return nil, fmt.Errorf("OCR 字典行数异常（%d）", len(keys))
	}
	e.keys = keys
	return e, nil
}

func (e *engine) apiFn(slot int) uintptr {
	return *(*uintptr)(unsafe.Pointer(e.api + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
}

func callFn(fn uintptr, args ...uintptr) uintptr {
	if fn == 0 {
		return 0
	}
	if len(args) == 0 {
		r, _, _ := syscall.Syscall(fn, 0, 0, 0, 0)
		return r
	}
	r, _, _ := syscall.SyscallN(fn, args...)
	return r
}

func cString(p uintptr) string {
	if p == 0 {
		return ""
	}
	var n int
	for n < 1<<20 {
		if *(*byte)(unsafe.Pointer(p + uintptr(n))) == 0 {
			break
		}
		n++
	}
	if n == 0 {
		return ""
	}
	return string(unsafe.Slice((*byte)(unsafe.Pointer(p)), n))
}

type osVersionInfoExW struct {
	size        uint32
	major       uint32
	minor       uint32
	build       uint32
	platformID  uint32
	csd         [128]uint16
	spMajor     uint16
	spMinor     uint16
	suiteMask   uint16
	productType byte
	reserved    byte
}

func isWin7OrOlder() bool {
	var vi osVersionInfoExW
	vi.size = uint32(unsafe.Sizeof(vi))
	r, _, _ := procRtlGetVersion.Call(uintptr(unsafe.Pointer(&vi)))
	if r != 0 {
		return false
	}
	return vi.major < 6 || (vi.major == 6 && vi.minor <= 1)
}

func loadLibraryQuiet(path string) (uintptr, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	dir, _ := syscall.UTF16PtrFromString(filepath.Dir(path))
	procSetDllDirectoryW.Call(uintptr(unsafe.Pointer(dir)))
	h, _, lerr := procLoadLibraryW.Call(uintptr(unsafe.Pointer(p)))
	empty, _ := syscall.UTF16PtrFromString("")
	procSetDllDirectoryW.Call(uintptr(unsafe.Pointer(empty)))
	runtime.KeepAlive(p)
	runtime.KeepAlive(dir)
	runtime.KeepAlive(empty)
	if h == 0 {
		return 0, fmt.Errorf("LoadLibrary(%s)：%v", path, lerr)
	}
	return h, nil
}

func getProcAddress(h uintptr, name string) (uintptr, error) {
	np, err := syscall.BytePtrFromString(name)
	if err != nil {
		return 0, err
	}
	r, _, lerr := procGetProcAddress.Call(h, uintptr(unsafe.Pointer(np)))
	runtime.KeepAlive(np)
	if r == 0 {
		return 0, fmt.Errorf("找不到导出函数 %s：%v", name, lerr)
	}
	return r, nil
}

func (e *engine) loadRuntime(dir string) error {
	modern := filepath.Join(dir, "onnxruntime.dll")
	win7 := filepath.Join(dir, "win7", "onnxruntime.dll")
	candidates := []string{modern, win7}
	if isWin7OrOlder() {
		candidates = []string{win7, modern}
	}
	var lastErr error
	for _, c := range candidates {
		if st, err := os.Stat(c); err != nil || st.IsDir() {
			continue
		}
		h, err := loadLibraryQuiet(c)
		if err != nil {
			lastErr = err
			continue
		}
		fnBase, err := getProcAddress(h, "OrtGetApiBase")
		if err != nil {
			lastErr = err
			continue
		}
		apiBase := callFn(fnBase)
		if apiBase == 0 {
			lastErr = errors.New("OrtGetApiBase() 返回空")
			continue
		}
		fnGetAPI := *(*uintptr)(unsafe.Pointer(apiBase))
		var api uintptr
		for v := ortAPIVersion; v >= 1; v-- {
			api = callFn(fnGetAPI, uintptr(v))
			if api != 0 {
				break
			}
		}
		if api == 0 {
			lastErr = errors.New("ONNX Runtime API 版本不兼容")
			continue
		}
		e.api = api
		return nil
	}
	if lastErr == nil {
		lastErr = errors.New("onnxruntime.dll 不存在")
	}
	return fmt.Errorf("加载 ONNX Runtime 失败（%s）：%v", dir, lastErr)
}

func (e *engine) releaseStatus(st uintptr) {
	if st != 0 {
		callFn(e.apiFn(slotReleaseStatus), st)
	}
}

func (e *engine) check(st uintptr, op string) error {
	if st == 0 {
		return nil
	}
	msg := ""
	if fn := e.apiFn(slotGetErrorMessage); fn != 0 {
		if p := callFn(fn, st); p != 0 {
			msg = cString(p)
		}
	}
	callFn(e.apiFn(slotReleaseStatus), st)
	if msg == "" {
		msg = "未知错误"
	}
	return fmt.Errorf("%s 失败：%s", op, msg)
}

func (e *engine) initEnv() error {
	logID, _ := syscall.BytePtrFromString("Win7Harness-OCR")
	var env uintptr
	st := callFn(e.apiFn(slotCreateEnv), ortLoggingError, uintptr(unsafe.Pointer(logID)), uintptr(unsafe.Pointer(&env)))
	runtime.KeepAlive(logID)
	if err := e.check(st, "CreateEnv"); err != nil {
		return err
	}
	if env == 0 {
		return errors.New("CreateEnv 返回空环境")
	}
	e.env = env
	return nil
}

func (e *engine) initMemory() error {
	var memInfo uintptr
	st := callFn(e.apiFn(slotCreateCpuMemoryInfo), ortArenaAllocator, ortMemTypeDefault, uintptr(unsafe.Pointer(&memInfo)))
	if err := e.check(st, "CreateCpuMemoryInfo"); err != nil {
		return err
	}
	if memInfo == 0 {
		return errors.New("CreateCpuMemoryInfo 返回空内存描述")
	}
	e.memInfo = memInfo
	var alloc uintptr
	st = callFn(e.apiFn(slotGetDefaultAllocator), uintptr(unsafe.Pointer(&alloc)))
	if err := e.check(st, "GetAllocatorWithDefaultOptions"); err != nil {
		e.releaseMemory()
		return err
	}
	if alloc == 0 {
		e.releaseMemory()
		return errors.New("GetAllocatorWithDefaultOptions 返回空分配器")
	}
	e.allocator = alloc
	return nil
}

func (e *engine) releaseEnv() {
	if e.env != 0 {
		callFn(e.apiFn(slotReleaseEnv), e.env)
		e.env = 0
	}
}

func (e *engine) releaseMemory() {
	if e.memInfo != 0 {
		callFn(e.apiFn(slotReleaseMemoryInfo), e.memInfo)
		e.memInfo = 0
	}
}

func (e *engine) releaseSession(s *ortSession) {
	if s != nil && s.sess != 0 {
		callFn(e.apiFn(slotReleaseSession), s.sess)
		s.sess = 0
	}
}

func (e *engine) releaseValue(v uintptr) {
	if v != 0 {
		callFn(e.apiFn(slotReleaseValue), v)
	}
}

func (e *engine) createSession(modelPath string) (*ortSession, error) {
	mb, err := os.ReadFile(modelPath)
	if err != nil {
		return nil, fmt.Errorf("读取模型 %s 失败：%v", filepath.Base(modelPath), err)
	}
	if len(mb) == 0 {
		return nil, fmt.Errorf("模型 %s 为空", filepath.Base(modelPath))
	}
	var so uintptr
	st := callFn(e.apiFn(slotCreateSessionOptions), uintptr(unsafe.Pointer(&so)))
	if err := e.check(st, "CreateSessionOptions"); err != nil {
		return nil, err
	}
	if so == 0 {
		return nil, errors.New("CreateSessionOptions 返回空")
	}
	defer callFn(e.apiFn(slotReleaseSessionOptions), so)
	e.releaseStatus(callFn(e.apiFn(slotSetIntraOpThreads), so, 1))
	e.releaseStatus(callFn(e.apiFn(slotSetGraphOptimization), so, 99)) // ORT_ENABLE_ALL
	var sess uintptr
	st = callFn(e.apiFn(slotCreateSessionFromArray), e.env,
		uintptr(unsafe.Pointer(&mb[0])), uintptr(len(mb)), so, uintptr(unsafe.Pointer(&sess)))
	runtime.KeepAlive(mb)
	if err := e.check(st, "CreateSessionFromArray("+filepath.Base(modelPath)+")"); err != nil {
		return nil, err
	}
	if sess == 0 {
		return nil, fmt.Errorf("模型 %s 建立会话返回空", filepath.Base(modelPath))
	}
	var inCount, outCount uintptr
	st = callFn(e.apiFn(slotSessionGetInputCount), sess, uintptr(unsafe.Pointer(&inCount)))
	if err := e.check(st, "SessionGetInputCount"); err != nil {
		callFn(e.apiFn(slotReleaseSession), sess)
		return nil, err
	}
	st = callFn(e.apiFn(slotSessionGetOutputCount), sess, uintptr(unsafe.Pointer(&outCount)))
	if err := e.check(st, "SessionGetOutputCount"); err != nil {
		callFn(e.apiFn(slotReleaseSession), sess)
		return nil, err
	}
	if inCount < 1 || outCount < 1 {
		callFn(e.apiFn(slotReleaseSession), sess)
		return nil, errors.New("模型输入/输出数量异常")
	}
	var inName, outName uintptr
	st = callFn(e.apiFn(slotSessionGetInputName), sess, 0, e.allocator, uintptr(unsafe.Pointer(&inName)))
	if err := e.check(st, "SessionGetInputName"); err != nil {
		callFn(e.apiFn(slotReleaseSession), sess)
		return nil, err
	}
	st = callFn(e.apiFn(slotSessionGetOutputName), sess, 0, e.allocator, uintptr(unsafe.Pointer(&outName)))
	if err := e.check(st, "SessionGetOutputName"); err != nil {
		callFn(e.apiFn(slotReleaseSession), sess)
		return nil, err
	}
	if inName == 0 || outName == 0 {
		callFn(e.apiFn(slotReleaseSession), sess)
		return nil, errors.New("模型输入/输出名称为空")
	}
	return &ortSession{sess: sess, inName: inName, outName: outName}, nil
}

func (e *engine) run(sess *ortSession, input []float32, shape []int64) ([]float32, []int64, error) {
	if len(input) == 0 || len(shape) == 0 {
		return nil, nil, errors.New("OCR 推理输入为空")
	}
	var tensor uintptr
	st := callFn(e.apiFn(slotCreateTensor), e.memInfo,
		uintptr(unsafe.Pointer(&input[0])), uintptr(len(input)*4),
		uintptr(unsafe.Pointer(&shape[0])), uintptr(len(shape)), ortTensorFloat,
		uintptr(unsafe.Pointer(&tensor)))
	runtime.KeepAlive(input)
	runtime.KeepAlive(shape)
	if err := e.check(st, "CreateTensorWithDataAsOrtValue"); err != nil {
		return nil, nil, err
	}
	defer e.releaseValue(tensor)
	inNames := [1]uintptr{sess.inName}
	inputs := [1]uintptr{tensor}
	outNames := [1]uintptr{sess.outName}
	outputs := [1]uintptr{0}
	st = callFn(e.apiFn(slotRun), sess.sess, 0,
		uintptr(unsafe.Pointer(&inNames[0])), uintptr(unsafe.Pointer(&inputs[0])), 1,
		uintptr(unsafe.Pointer(&outNames[0])), 1,
		uintptr(unsafe.Pointer(&outputs[0])))
	runtime.KeepAlive(input)
	runtime.KeepAlive(inNames)
	runtime.KeepAlive(inputs)
	runtime.KeepAlive(outNames)
	runtime.KeepAlive(outputs)
	if err := e.check(st, "Run"); err != nil {
		return nil, nil, err
	}
	outVal := outputs[0]
	if outVal == 0 {
		return nil, nil, errors.New("OCR 推理未返回输出张量")
	}
	defer e.releaseValue(outVal)
	var info uintptr
	st = callFn(e.apiFn(slotGetTensorTypeAndShape), outVal, uintptr(unsafe.Pointer(&info)))
	if err := e.check(st, "GetTensorTypeAndShape"); err != nil {
		return nil, nil, err
	}
	if info == 0 {
		return nil, nil, errors.New("获取输出张量形状失败")
	}
	defer callFn(e.apiFn(slotReleaseTensorShapeInfo), info)
	var ndim uintptr
	st = callFn(e.apiFn(slotGetDimensionsCount), info, uintptr(unsafe.Pointer(&ndim)))
	if err := e.check(st, "GetDimensionsCount"); err != nil {
		return nil, nil, err
	}
	dims := make([]int64, int(ndim))
	if ndim > 0 {
		st = callFn(e.apiFn(slotGetDimensions), info, uintptr(unsafe.Pointer(&dims[0])), ndim)
		if err := e.check(st, "GetDimensions"); err != nil {
			return nil, nil, err
		}
	}
	var elems uintptr
	st = callFn(e.apiFn(slotGetShapeElementCount), info, uintptr(unsafe.Pointer(&elems)))
	if err := e.check(st, "GetTensorShapeElementCount"); err != nil {
		return nil, nil, err
	}
	n := int(elems)
	if n <= 0 {
		prod := int64(1)
		for _, d := range dims {
			prod *= d
		}
		if prod <= 0 || prod > 1<<30 {
			return nil, nil, fmt.Errorf("输出张量形状异常：%v", dims)
		}
		n = int(prod)
	}
	var dataPtr uintptr
	st = callFn(e.apiFn(slotGetTensorMutableData), outVal, uintptr(unsafe.Pointer(&dataPtr)))
	if err := e.check(st, "GetTensorMutableData"); err != nil {
		return nil, nil, err
	}
	if dataPtr == 0 {
		return nil, nil, errors.New("输出张量数据指针为空")
	}
	out := make([]float32, n)
	copy(out, unsafe.Slice((*float32)(unsafe.Pointer(dataPtr)), n))
	return out, dims, nil
}

func toNchw(img *image.RGBA, mean, std [3]float32) []float32 {
	w := img.Rect.Dx()
	h := img.Rect.Dy()
	plane := w * h
	out := make([]float32, plane*3)
	for y := 0; y < h; y++ {
		row := img.Pix[y*img.Stride:]
		for x := 0; x < w; x++ {
			p := x * 4
			i := y*w + x
			out[i] = (float32(row[p+2])/255 - mean[0]) / std[0]
			out[plane+i] = (float32(row[p+1])/255 - mean[1]) / std[1]
			out[2*plane+i] = (float32(row[p])/255 - mean[2]) / std[2]
		}
	}
	return out
}

func resizeRegion(src *image.RGBA, rect image.Rectangle, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.BiLinear.Scale(dst, dst.Bounds(), src, rect, xdraw.Src, nil)
	return dst
}

// detectBoxes 从 det 概率图提取文本框（连通域），坐标还原到原图像素。
func detectBoxes(prob []float32, rw, rh, w, h, maxBoxes int) []image.Rectangle {
	if len(prob) < rw*rh {
		return nil
	}
	bin := make([]bool, rw*rh)
	for i := 0; i < rw*rh; i++ {
		bin[i] = prob[i] > ocrDetThresh
	}
	visited := make([]bool, rw*rh)
	stack := make([]int, 0, 256)
	scaleX := float64(w) / float64(rw)
	scaleY := float64(h) / float64(rh)
	boxes := make([]image.Rectangle, 0, 32)
	for seed := 0; seed < len(bin); seed++ {
		if !bin[seed] || visited[seed] {
			continue
		}
		stack = stack[:0]
		stack = append(stack, seed)
		visited[seed] = true
		x0, y0, x1, y1, area := rw, rh, -1, -1, 0
		for len(stack) > 0 {
			cur := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			cx, cy := cur%rw, cur/rw
			area++
			if cx < x0 {
				x0 = cx
			}
			if cx > x1 {
				x1 = cx
			}
			if cy < y0 {
				y0 = cy
			}
			if cy > y1 {
				y1 = cy
			}
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					nx, ny := cx+dx, cy+dy
					if nx < 0 || ny < 0 || nx >= rw || ny >= rh {
						continue
					}
					ni := ny*rw + nx
					if bin[ni] && !visited[ni] {
						visited[ni] = true
						stack = append(stack, ni)
					}
				}
			}
		}
		bh := y1 - y0 + 1
		if area < ocrMinBoxArea || bh < ocrMinBoxHeight {
			continue
		}
		padX := 4
		padY := int(float64(bh)*scaleY*0.5) + 2
		if padY < 4 {
			padY = 4
		}
		px0 := int(float64(x0)*scaleX) - padX
		py0 := int(float64(y0)*scaleY) - padY
		px1 := int(float64(x1+1)*scaleX) + padX
		py1 := int(float64(y1+1)*scaleY) + padY
		if px0 < 0 {
			px0 = 0
		}
		if py0 < 0 {
			py0 = 0
		}
		if px1 > w {
			px1 = w
		}
		if py1 > h {
			py1 = h
		}
		if px1-px0 < 12 || py1-py0 < 10 {
			continue
		}
		boxes = append(boxes, image.Rect(px0, py0, px1, py1))
	}
	sort.Slice(boxes, func(i, j int) bool {
		return boxes[i].Dx()*boxes[i].Dy() > boxes[j].Dx()*boxes[j].Dy()
	})
	if len(boxes) > maxBoxes {
		boxes = boxes[:maxBoxes]
	}
	return boxes
}

func (e *engine) recognizeBox(img *image.RGBA, rc image.Rectangle) (Line, bool, error) {
	if rc.Dx() < 8 || rc.Dy() < 8 {
		return Line{}, false, nil
	}
	ch := 48
	cw := int(math.Round(float64(rc.Dx()) * float64(ch) / float64(rc.Dy())))
	if cw < 16 {
		cw = 16
	}
	if cw > 640 {
		cw = 640
	}
	crop := resizeRegion(img, rc, cw, ch)
	recIn := toNchw(crop, recMean, recStd)
	outp, dims, err := e.run(e.rec, recIn, []int64{1, 3, int64(ch), int64(cw)})
	if err != nil {
		return Line{}, false, err
	}
	if len(dims) != 3 {
		return Line{}, false, nil
	}
	steps, classes := int(dims[1]), int(dims[2])
	if steps <= 0 || classes <= 0 || len(outp) < steps*classes {
		return Line{}, false, nil
	}
	var b strings.Builder
	last := -1
	chars := 0
	confSum := 0.0
	for t := 0; t < steps; t++ {
		best, bestVal := 0, float32(-1)
		base := t * classes
		for c := 0; c < classes; c++ {
			v := outp[base+c]
			if v > bestVal {
				bestVal = v
				best = c
			}
		}
		if best != 0 && best != last {
			chars++
			confSum += float64(bestVal)
			if best <= len(e.keys) {
				b.WriteString(e.keys[best-1])
			} else {
				b.WriteByte('?')
			}
		}
		last = best
	}
	text := strings.TrimSpace(b.String())
	if chars == 0 || text == "" {
		return Line{}, false, nil
	}
	conf := confSum / float64(chars)
	if conf < ocrMinTextConf {
		return Line{}, false, nil
	}
	return Line{
		X:          rc.Min.X,
		Y:          rc.Min.Y,
		Width:      rc.Dx(),
		Height:     rc.Dy(),
		Text:       text,
		Confidence: math.Round(conf*1000) / 1000,
	}, true, nil
}

func (e *engine) recognize(img *image.RGBA) ([]Line, error) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("OCR 输入图像为空")
	}
	if int64(w)*int64(h) > 25_000_000 {
		return nil, fmt.Errorf("OCR 输入图像过大（%d×%d）", w, h)
	}
	k := 1.0
	minSide := math.Min(float64(w), float64(h))
	if minSide < ocrDetMinSide {
		k = ocrDetMinSide / minSide
	}
	maxSide := math.Max(float64(w), float64(h))
	if maxSide*k > ocrDetMaxSide {
		k = ocrDetMaxSide / maxSide
	}
	rw := int(float64(w)*k) / 32 * 32
	rh := int(float64(h)*k) / 32 * 32
	if rw < 32 {
		rw = 32
	}
	if rh < 32 {
		rh = 32
	}
	detImg := resizeRegion(img, b, rw, rh)
	detIn := toNchw(detImg, detMean, detStd)
	prob, _, err := e.run(e.det, detIn, []int64{1, 3, int64(rh), int64(rw)})
	if err != nil {
		return nil, err
	}
	boxes := detectBoxes(prob, rw, rh, w, h, ocrMaxBoxes)
	lines := make([]Line, 0, len(boxes))
	for _, rc := range boxes {
		line, ok, err := e.recognizeBox(img, rc)
		if err != nil {
			return nil, err
		}
		if ok {
			lines = append(lines, line)
		}
	}
	sort.Slice(lines, func(i, j int) bool {
		rowI, rowJ := lines[i].Y/12, lines[j].Y/12
		if rowI != rowJ {
			return rowI < rowJ
		}
		if lines[i].Y != lines[j].Y {
			return lines[i].Y < lines[j].Y
		}
		return lines[i].X < lines[j].X
	})
	return lines, nil
}
