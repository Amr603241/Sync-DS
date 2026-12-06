# خطة التطوير والإصلاح الشاملة — Sync DS v3.1.0-ds.1 Implementation Plan

> **For agentic workers:** عند الموافقة على الخطة، يتم التنفيذ مرحلياً وفق نهج TDD (كتابة الاختبار الفاشل ← التحقق ← كتابة الحد الأدنى من الكود النظيف ← التحقق من النجاح ← الالتزام)، مع الحفاظ على التوافق الكامل مع معمارية `Syncthing` ووحدات `Sync DS` المستقلة (`lib/osutil`, `lib/diagnostics`, `lib/api`, `gui/default/syncthing/syncds/`).

**الهدف (Goal):** حل مشكلة تعذّر تشغيل ورفع صلاحيات خدمة Windows (`SyncDS`) على الأجهزة الأخرى بشكل جذري، وإضافة أيقونة شريط مهام أصلية لنظام Windows (`Sync DS Tray`) خالية من الاعتماديات الخارجية (`Pure Go / Win32 API`)، وتقديم 4 ميزات عملية موجّهة لبيئات الشركات والأجهزة المتعددة.

**بيانات الإصدار (Version Metadata):**
- **الإصدار الفعلي الحالي في المستودع:** `v3.0.2-ds.1` (آخر وسم Git على الفرع `main`، والتزام `435edb1b9`، وآخر إصدار منشور على GitHub مع أداة `build.go` عبر `getVersion()`).
- **الإصدار المستهدف للخطة:** `v3.1.0-ds.1` (ترقية فرعية رئيسية `Minor Bump` نظراً لإضافة مكونات أصلية جديدة لسطح المكتب والخدمة وواجهات API وميزات نشر وجدولة جديدة).

**المعمارية (Architecture):** فصل منطق نظام التشغيل والأذونات (`lib/osutil`) ومنطق النطاق (`lib/diagnostics`, `lib/stats` / `lib/bandwidth`) عن طبقة واجهة HTTP (`lib/api`) وطبقة الأوامر الطرفية وشريط المهام (`cmd/syncthing/service*.go`, `cmd/syncthing/tray*.go`, `lib/tray/`) وطبقة العرض (`gui/default/syncthing/syncds/`).

**المكوّنات والتقنيات (Tech Stack):** Go 1.26+/1.27 (`CGO_ENABLED=0` على Windows، `golang.org/x/sys/windows`، Win32 `shell32.dll`/`user32.dll`/`advapi32.dll`)، PowerShell UAC Wrapper، AngularJS (`syncthing.syncds`)، RTL CSS/i18n (`lang-ar.json` / `lang-en.json`).

---

## Global Constraints
- التوافق الصارم مع البناء المتقاطع (`GOOS=windows GOARCH=amd64` و`arm64` بدون `CGo` وبوجود وسم `!windows` للمنصات الأخرى `Linux/macOS`).
- عدم استخدام أي مكتبات تعتمد على `gcc` أو `CGo` لأيقونة شريط المهام حتى يظل سكربت [`script/publish_release.ps1`](script/publish_release.ps1) قادراً على بناء جميع المنصات الخمس من بيئة واحدة.
- عدم طباعة أو تخزين مفاتيح التشفير أو `X-API-Key` في أي سجلات أو قوالب نشر بدون تشفير/تحذير صريح، والتحقق من أذونات المسؤول والصلاحيات الأمنية قبل أي تعديل في النظام.
- كل ميزة أو إصلاح يُختبر بوحدات اختبار حتمية (`go test -count=1`) واختبارات تكامل/واجهة قبل الانتقال للمرحلة التالية.

## Review Focus (حالات الفشل الحرجة الواجب تغطيتها بالاختبارات)
1. **رفض UAC من المستخدم (`ERROR_CANCELLED` / `1223`) أو فشل العملية المرفوعة بعد القبول:** يجب ألا ينتظر الخادم بلا نهاية أو يُرجع نجاحاً كاذباً؛ بل يلتقط رمز الخروج والرسالة الحقيقية من الملف المرحلي ويعيد السبب الدقيق للواجهة فوراً.
2. **نقل `sync-ds.exe` إلى مجلد جديد أو جهاز جديد دون صلاحيات `LocalSystem` على مجلد البيانات:** `service install/repair` يجب أن يحدّث `BinaryPathName` إذا كان قديماً ويمنح أذونات القراءة/الكتابة لـ `NT AUTHORITY\SYSTEM` و`BUILTIN\Administrators` ويُنشئ `config.xml` عند الحاجة.
3. **تشغيل الخدمة في الجلسة `Session 0` (بدون شاشة) مع تشغيل الأيقونة `tray` في جلسة المستخدم:** يجب ألا يحاول كود الخدمة إنشاء نافذة `Win32` أو يعلّق بانتظار واجهة رسومية، ويجب أن تكتشف الأيقونة تلقائياً تشغيل/إعادة تشغيل الخدمة عبر `/rest/system/status` و`/rest/system/daemon`.
4. **تشغيل `tray` في الوقت نفسه مع خدمة `SyncDS`:** يجب ألا تتضارب أقفال قاعدة البيانات (`lock file`)؛ فالأيقونة عميل خفيف يقرأ عنوان المنفذ و`apikey` ويتصل بالـ API فقط دون تشغيل محرك مزامنة ثانٍ.
5. **تطبيق جداول السرعة (`QoS Schedule`) عند عبور منتصف الليل (مثل `22:00 -> 06:00`) أو تعارض المنافذ مع نطاقات Hyper-V المحجوزة:** يجب اختبار حساب الفترات المتقاطعة ليلياً والتمييز بين المنافذ المشغولة بعملية والمحجوزة من النظام.

---

## القسم الأول: تشخيص وإصلاح "خدمة ويندوز في الخلفية" على الأجهزة الأخرى

### التشخيص الدقيق للأعطال الموجودة حالياً في الكود:
بفحص الملفات الخمسة المطلوبة ظهر 4 أسباب جذرية مترابطة تسبب رسالة `مثبّتة | متوقف | يتطلب صلاحيات المسؤول (UAC)` وفشل التشغيل على الأجهزة الأخرى:

1. **فشل `RunElevated` الصامت وعدم الانتظار أو قراءة الخطأ الحقيقي ([`lib/osutil/service_windows.go:54-75`](lib/osutil/service_windows.go#L54-L75)):**
   - الدالة الحالية تستخدم `windows.ShellExecute(0, "runas", ...)` الذي يعود فوراً دون انتظار انتهاء الأمر المرفوع ودون تمرير `stdout/stderr` أو `exit code`.
   - وإذا نجحت نافذة UAC لكن `sync-ds.exe service install --start` فشل داخلياً (مثلاً بسبب رفض SCM أو قفل مجلد أو مسار مفقود)، تعتقد الواجهة ([`syncthingController.js:2140-2142`](gui/default/syncthing/core/syncthingController.js#L2140-L2142)) أن الأمر نجح وتنتظر `2500ms` فقط ثم تظهر `Stopped` دون سبب!
   - إضافةً إلى ذلك، على بعض إعدادات Windows 10/11 وServer عندما يكون `SyncDS` يعمل أصلاً تحت مستخدم محدود أو من سياق غير تفاعلي، يفشل `ShellExecute` مباشرة أو تمنع السياسة نافذة `runas` دون شرح.

2. **تجاهل تحديث `binPath` عند إعادة التثبيت أو نقل الملف بين مجلدات/أجهزة ([`lib/osutil/service_windows.go:143-146`](lib/osutil/service_windows.go#L143-L146)):**
   - في `Install()` يوجد:
     ```go
     if existing, err := scm.OpenService(m.serviceName); err == nil {
         existing.Close()
         return nil // Already installed
     }
     ```
   - إذا انتقل ملف `sync-ds.exe` لمجلد آخر (مثلاً من `Downloads` إلى `C:\SyncDS`) أو كانت الخدمة تشير لمسار قديم/خاطئ أو بدون `--home=...`، يُرجع `Install()` نجاحاً فورياً دون تحديث مسار الخدمة (`BinaryPathName`) في SCM!

3. **تضارب مسارات البيانات والأذونات لحساب `LocalSystem` ([`lib/api/api_persistence.go:48-65`](lib/api/api_persistence.go#L48-L65) مقابل [`cmd/syncthing/service.go:43-75`](cmd/syncthing/service.go#L43-L75)):**
   - مسار الويب (`resolveLaunchDirArgs`) لا يتحقق من وجود ملف محمول `config.xml` بجانب `sync-ds.exe` كما يفعل CLI (`resolveServiceDirArgs`).
   - على الأجهزة الجديدة، عندما يكون مجلد البيانات داخل `%LOCALAPPDATA%\Syncthing` (أو تحت مجلد مستخدم بقيود ACL خاصة أو أسماء/إعدادات OneDrive)، قد يفتقر حساب `LocalSystem` لصلاحيات كاملة أو يفقد المسار عند اختلاف المستخدم أو غياب التهيئة الأولية.
   - لا يوجد مسار مشترك اختياري قياسي (`C:\ProgramData\SyncDS`) أو ضبط تلقائي لأذونات NTFS (`icacls` / Windows ACLs).

4. **غياب كشف سبب التوقف الفعلي وسجل الأحداث في الواجهة ([`lib/osutil/service.go:28-37`](lib/osutil/service.go#L28-L37) و[`cmd/syncthing/service_windows.go`](cmd/syncthing/service_windows.go)):**
   - بنية `ServiceStatus` لا تحمل `BinaryPath`, `ConfiguredArgs`, `Win32ExitCode`, `ServiceSpecificExitCode`, `LastEventError`, `DataDirWritableBySystem`.
   - دالة `runWindowsService` في [`cmd/syncthing/service_windows.go`](cmd/syncthing/service_windows.go) تشغّل `runSyncthingApp` مباشرة بدون تهيئة سجل الملف `syncthing.log` ولا تسجّل خطأ التوقف التشخيصي، بينما شاشة الإعدادات في [`settingsModalView.html:388-422`](gui/default/syncthing/settings/settingsModalView.html#L388-L422) لا تعرض سوى 3 شارات مقتضبة بدون سبب العطل أو زر إصلاح.

---

### خطة الإصلاح الجذرية للخدمة (المرحلة 1):

#### Task 1.1: رفع صلاحيات موثوق عبر PowerShell + التقاط النتيجة والخطأ الحقيقي
**Files:**
- Modify: `lib/osutil/service.go`, `lib/osutil/service_windows.go`, `lib/osutil/service_others.go`
- Test: `lib/osutil/service_windows_test.go` (جديد)

**التفاصيل البرمجية:**
- إضافة هيكل `ElevationResult` وخطأين مميزين `ErrElevationCancelled` و`ErrElevationFailed`:
  ```go
  type ElevationResult struct {
      ExitCode int    `json:"exitCode"`
      Output   string `json:"output,omitempty"`
  }
  func RunElevatedWithResult(ctx context.Context, exePath string, args []string) (ElevationResult, error)
  ```
- الآلية في Windows:
  1. إنشاء ملف مؤقت للنتيجة `%TEMP%\syncds-uac-<rand>.log` وإضافة معامل داخلي أو تشغيل `powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -WindowStyle Hidden` ينفّذ:
     `Start-Process -FilePath <exePath> -ArgumentList <quotedArgs> -Verb RunAs -Wait -PassThru` مع توجيه مخرجات العملية المرفوعة (`--elevated-output=<tmpLog>` في `serviceCmd` أو إعادة توجيه `cmd.exe /c` داخل العملية المرفوعة) وإرجاع `ExitCode` الدقيق!
  2. إذا ألغى المستخدم نافذة UAC (`Win32Exception 1223`)، يُرجع فوراً `ErrElevationCancelled` برسالة واضحة (`تم إلغاء طلب صلاحيات المسؤول من قبل المستخدم / UAC prompt cancelled`).
  3. إذا عاد `ExitCode != 0`، يقرأ محتوى السجل المرحلي ويعيده ضمن الخطأ للواجهة بدلاً من الفشل الصامت.
  4. الإبقاء على `RunElevated(exePath, args)` كغلاف متوافق يعتمد على `RunElevatedWithResult`.

#### Task 1.2: توحيد مسارات الخدمة المحمولة والمشتركة وإصلاح أذونات المجلد (`Portable / ProgramData / ACL`)
**Files:**
- Create: `lib/osutil/service_paths_windows.go`, `lib/osutil/service_paths_others.go`
- Modify: `cmd/syncthing/service.go`, `lib/osutil/service_windows.go`, `lib/api/api_persistence.go`
- Test: `lib/osutil/service_paths_test.go`, `cmd/syncthing/service_test.go`

**التفاصيل البرمجية:**
- توحيد منطق اختيار مجلد الخدمة في دالة مشتركة `osutil.ResolveServiceDataDir(opts ServiceDirOptions)`:
  - الأولوية (1): `--service-home=<path>` أو قيمة صريحة `shared` (`%ProgramData%\SyncDS`) / `portable` (`<exeDir>`).
  - الأولوية (2): وضع **Portable** تلقائي — إذا وُجد `config.xml` أو ملف علامة `.syncds-portable` بجانب `sync-ds.exe`، يُستخدم `<exeDir>` تلقائياً.
  - الأولوية (3): `--home` / `--config` / `--data` الحالية للمستخدم.
  - الأولوية (4 - عند التشغيل بدون إعداد مسبق على جهاز جديد): تهيئة `C:\ProgramData\SyncDS` (أو مجلد المستخدم الحالي مع تهيئة `config.xml` مسبقاً إن لزم).
- دالة `EnsureServiceDirectoryPermissions(dirPath string)`:
  - تتأكد من وجود المجلد وتمنح حساب `NT AUTHORITY\SYSTEM` ومجموعة `BUILTIN\Administrators` صلاحية كاملة متوارثة `(OI)(CI)F` عبر Windows API / `icacls` بحيث لا يفشل `LocalSystem` أبداً عند بدء الخدمة على أي جهاز Windows 10/11 أو Server.
- تحديث `Install()` وإضافة `Repair()` في `ServiceManager`:
  - إذا كانت الخدمة مثبّتة مسبقاً ولكن `BinaryPathName` أو `ServiceHome` تغيّر (مثلاً بعد نقل `sync-ds.exe`) أو `StartType != Automatic`، تقوم `Install`/`Repair` بإيقاف الخدمة مؤقتاً (إن كانت تعمل)، وتحديث `mgr.Config` (`UpdateConfig`) + `SetRecoveryActions` + إصلاح أذونات المجلد + تشغيل الخدمة.

#### Task 1.3: تشخيص سبب التوقف من Windows Event Log + تسجيل الأخطاء في الخدمة + زر "إصلاح وتشغيل بنقرة واحدة"
**Files:**
- Modify: `lib/osutil/service.go`, `lib/osutil/service_windows.go`, `cmd/syncthing/service_windows.go`, `lib/api/api_persistence.go`, `gui/default/syncthing/syncds/persistenceService.js`, `gui/default/syncthing/core/syncthingController.js`, `gui/default/syncthing/settings/settingsModalView.html`, `gui/default/assets/lang/lang-ar.json`, `gui/default/assets/lang/lang-en.json`
- Test: `lib/api/api_persistence_test.go`

**التفاصيل البرمجية:**
- توسيع `ServiceStatus` بالحقول: `BinaryPath`, `ServiceHome`, `Win32ExitCode`, `ServiceSpecificExitCode`, `LastError`, `RepairRecommended`.
- في [`lib/osutil/service_windows.go`](lib/osutil/service_windows.go): عند `Status()` وخاصةً عند `Installed && !Running`:
  - قراءة `SERVICE_STATUS_PROCESS` للحصول على `Win32ExitCode` و`ServiceSpecificExitCode`.
  - قراءة آخر حدث خطأ/تحذير خاص بـ `SyncDS` من سجل Windows (`Get-WinEvent` أو `wevtapi.dll` لـ `Service Control Manager` المعرّفات `7000, 7001, 7009, 7023, 7024, 7031, 7034` المذكور فيها `SyncDS` أو `Sync DS`) + فحص ملف `service-last-error.log` داخل مجلد البيانات.
  - التحقق مما إذا كان `BinaryPathName` يشير إلى نفس `os.Executable()` الحالي ومما إذا كان مجلد البيانات قابلاً للوصول.
- في [`cmd/syncthing/service_windows.go`](cmd/syncthing/service_windows.go): توجيه سجلات الخدمة أيضاً إلى `locations.LogFile` (`syncthing.log`) وعند فشل الإقلاع (`ExitError`) كتابة آخر خطأ إلى `service-last-error.log`.
- في API (`/rest/system/daemon`) وواجهة المستخدم (`settingsModalView.html`):
  - دعم إجراء `"repair"` (`sync-ds.exe service repair [--service-home=...] --start`) لإصلاح المسار والأذونات وإعادة التثبيت/التشغيل بضغطة واحدة.
  - عرض بطاقة تشخيص داخل قسم الخدمة توضح: المسار الفعلي للخدمة، آخر سبب توقف من سجل الأحداث، خيار مسار بيانات الخدمة (`المجلد الحالي` / `محمول بجانب البرنامج` / `مجلد مشترك C:\ProgramData\SyncDS`)، وزر **"إصلاح وتشغيل الخدمة بنقرة واحدة"**.

---

## القسم الثاني: أيقونة شريط المهام (`Windows System Tray Icon — Sync DS Tray`)

### الخيار المعماري النظيف:
تنفيذ أيقونة شريط مهام أصلية **مدمجة داخل نفس الملف التنفيذي عبر الأمر الفرعي `sync-ds.exe tray`** (مبنية بالكامل على `Pure Go` + Win32 API: `Shell_NotifyIconW`, `CreateWindowExW`, `CreatePopupMenu`, `TrackPopupMenuEx`, `SetClipboardData` في حزمة `lib/tray/` بدون أي `CGo` أو مكتبات طرف ثالث تحتاج `gcc`).
- تعمل الأيقونة كعميل خفيف في جلسة المستخدم الحالية (تمنع التكرار عبر Mutex `Local\SyncDSTraySingleton`) وتتواصل عبر HTTP مع النسخة النشطة (`127.0.0.1:8384` سواء كانت خدمة Windows `SyncDS` أو تشغيل مستخدم عادي).
- إذا لم تكن الخدمة ولا النسخة العادية تعمل عند تشغيل `sync-ds.exe tray --autostart`، يمكنها بدء `sync-ds.exe` حسب الوضع المُفعّل أو عرض أيقونة الحالة "متوقف" مع خيار التشغيل الفوري.

### خطة تنفيذ أيقونة شريط المهام (المرحلة 2):

#### Task 2.1: نواة شريط المهام الأصلية على Windows وحالات الأيقونة الأربع
**Files:**
- Create: `lib/tray/tray.go`, `lib/tray/tray_windows.go`, `lib/tray/tray_others.go`, `lib/tray/icons_windows.go`, `lib/tray/assets/*.ico` (4 أيقونات مُولّدة برمجياً أو مضمّنة عبر `//go:embed`)
- Test: `lib/tray/tray_test.go`

**التفاصيل البرمجية:**
- تعريف نموذج الحالة الحية `TraySnapshot`:
  - `State`: `syncing` (أخضر/سماوي متصل ويزامن) | `idle` (أخضر متصل ومتزامن) | `paused` (رمادي/برتقالي متوقف أو موقوف مؤقتاً) | `conflict_error` (أحمر عند وجود تعارضات أو أخطاء مجلدات) | `update_available` (بنفسجي عند توفر إصدار أحدث).
  - `ServiceInstalled`, `ServiceRunning`, `ProgressPct`, `InRateBps`, `OutRateBps`, `ConflictCount`, `LatestVersion`, `PausedAll`.
- دوال Win32 نقية:
  - تحميل 4 أيقونات `.ico` بدقة متعددة (`16x16`, `32x32`) عبر `CreateIconFromResourceEx` من الذاكرة (`//go:embed`) لتظهر حادة على شاشات HiDPI (`125%`, `150%`, `200%`).
  - تحديث `NOTIFYICONDATAW` ديناميكياً (`NIF_ICON | NIF_TIP | NIF_MESSAGE`) لعرض Tooltip حي (مثلاً: `Sync DS — متزامن • ↑ 1.4 MB/s ↓ 0 B/s`).

#### Task 2.2: القائمة السريعة (عربي/إنجليزي) + نسخ `STINV1` للحافظة + تحكم الخدمة والمزامنة
**Files:**
- Create: `lib/tray/client.go`, `lib/tray/menu_windows.go`, `lib/tray/clipboard_windows.go`, `lib/tray/locale.go`
- Test: `lib/tray/client_test.go`, `lib/tray/locale_test.go`

**عناصر القائمة اليمنى + النقر المزدوج (Natively Localized AR/EN حسب لغة الواجهة أو لغة Windows):**
1. فتح لوحة تحكم Sync DS (`http://127.0.0.1:8384` في المتصفح الافتراضي؛ النقر المزدوج على الأيقونة يفتحها مباشرة).
2. سطر الحالة الحية (عنوان غير قابل للنقر يوضح حالة الخدمة، نسبة المزامنة، وسرعة الرفع/التنزيل الحالية).
3. خط فاصل + التحكم في خدمة `SyncDS`: **تشغيل / إيقاف / إعادة تشغيل الخدمة** (مع استدعاء `RunElevatedWithResult` إذا لم يكن المستخدم مسؤولاً، أو `إصلاح الخدمة` إذا كانت بحالة عطل).
4. **إيقاف المزامنة مؤقتاً (Pause All)** / **استئناف المزامنة (Resume All)** عبر `POST /rest/system/pause` و`POST /rest/system/resume`.
5. **نسخ رمز الدعوة السريع (`STINV1`)** عبر `POST /rest/backup/invite` ونسخه مباشرة إلى حافظة Windows عبر `OpenClipboard` + `SetClipboardData(CF_UNICODETEXT)` مع إشعار تأكيد فوري.
6. عرض التعارضات / فحص التحديثات.
7. إغلاق أيقونة شريط المهام (`Exit Tray`).

#### Task 2.3: إشعارات Windows Toast الأصلية + ربط CLI وAuto-Start وسكربت النشر
**Files:**
- Create: `lib/tray/notify_windows.go`, `cmd/syncthing/tray.go`
- Modify: `cmd/syncthing/main.go`, `lib/osutil/autostart.go`, `lib/osutil/autostart_windows.go`, `lib/api/api_persistence.go`, `gui/default/syncthing/syncds/persistenceService.js`, `gui/default/syncthing/settings/settingsModalView.html`, `script/publish_release.ps1`
- Test: `lib/osutil/autostart_windows_test.go`, `cmd/syncthing/tray_test.go`

**التفاصيل البرمجية:**
- **الإشعارات (`notify_windows.go`):**
  - مراقبة أحداث `/rest/events` (`FolderCompletion`, `StateChanged`) + التحديث الدوري للتعارضات (`/rest/syncds/conflicts`) والإصدارات (`/rest/system/upgrade`):
    - عند اكتمال مزامنة مجلد بعد نشاط فعلي ← إشعار Windows Balloon/Toast (`اكتملت مزامنة المجلد ...`).
    - عند ازدياد عدد ملفات `.sync-conflict-*` ← إشعار تحذيري (`تم اكتشاف تعارض جديد في الملفات`).
    - عند توفر تحديث جديد (مثل `v3.1.1-ds.1`) ← إشعار توفر الإصدار (`يتوفر إصدار جديد من Sync DS`).
- **دمج التشغيل التلقائي (`Auto-Start + Tray`):**
  - توسيع `AutoStartStatus` بحقل `TrayEnabled` وإضافة مفتاح تسجيل مستقل أو معامل `--tray` في `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` (`SyncDSTray`: `"C:\SyncDS\sync-ds.exe" tray` أو مع `--home=...`).
  - عندما يعمل `SyncDS` كخدمة خلفية، يقوم خيار **"تشغيل أيقونة شريط المهام تلقائياً مع ويندوز"** بتشغيل الأيقونة فقط في جلسة المستخدم دون تعارض مع الخدمة؛ وإذا لم تكن الخدمة مثبّتة، يشغّل الأيقونة مع وضع التشغيل التلقائي الاعتيادي.
  - إضافة فحوصات الأيقونة (`./lib/tray/...`) والتحقق من بنائها نظيفاً في [`script/publish_release.ps1`](script/publish_release.ps1) وتحديث README/الترجمة.

---

## القسم الثالث: 4 ميزات جديدة نوعية مقترحة لبيئات الشركات والأجهزة المتعددة (المرحلة 3)

### الميزة 1: حزمة النشر السريع للأجهزة الجديدة (`One-Click Multi-PC Deployment Kit`)
* **ماذا تفعل؟**
  تولّد من داخل الواجهة ("نشر على جهاز جديد") أو من الطرفية (`sync-ds deploy-kit generate`) حزمة نشر خفيفة ذاتية الاكتفاء (`SyncDS-Deploy.ps1` + ملف تهيئة غير محتوي على كلمات سر صريحة + رمز دعوة `STINV1` موقّت + اختياري قوالب المجلدات). عند تشغيل السكربت بنقرة واحدة كمسؤول على أي جهاز Windows جديد:
  1. ينسخ `sync-ds.exe` إلى `C:\SyncDS\`، ويضبط مجلد البيانات وأذونات `LocalSystem`.
  2. يثبّت ويشغّل خدمة `SyncDS`، ويضيف قواعد جدار الحماية (`22000/8384/21027`)، ويفعّل أيقونة شريط المهام تلقائياً.
  3. يقرن الجهاز الجديد تلقائياً بالجهاز الرئيسي عبر رمز الدعوة (`STINV1`) ويشارك المجلدات المحددة مسبقاً.
* **الفائدة العملية للمستخدم:** بدلاً من قضاء 15 دقيقة على كل جهاز موظف أو فرع لنسخ الملفات وضبط الصلاحيات والجدار الناري وتبادل Device ID يدوياً، يتم إعداد أي جهاز جديد في أقل من 15 ثانية وبصفر أخطاء بشرية.
* **الملفات:** `lib/backup/deploykit.go` (أو `lib/deploy/`), `cmd/syncthing/deploy.go`, `lib/api/api_backup.go` (نقطة `POST /rest/backup/deploy-kit`), واجهة في `idqrModalView.html` / `settingsModalView.html`.

### الميزة 2: جدولة حدود السرعة حسب الأيام والساعات (`Scheduled Bandwidth QoS Profiles`)
* **ماذا تفعل؟**
  تسمح للمستخدم بوضع قواعد زمنية ذكية في الإعدادات (مثل: *أيام العمل الأحد–الخميس من 08:00 إلى 17:00 ← حد السرعة 5 MB/s "وضع المكتب"*، و*المساء وعطلة نهاية الأسبوع ← غير محدود "وضع التوربو"*، مع دعم القواعد العابرة لمنتصف الليل). يتولى محرك خلفي خفيف فحص التوقيت كل دقيقة وتحديث `MaxSendKbps` و`MaxRecvKbps` عبر `cfg.Modify()` مع إمكانية التجاوز المؤقت (Snooze for 1 hour) من الواجهة أو أيقونة شريط المهام.
* **الفائدة العملية للمستخدم:** تمنع Sync DS من سحب كامل سرعة الإنترنت أو اتصال VPN أثناء ساعات دوام الموظفين واجتماعاتهم، وتُطلق كامل السرعة تلقائياً بعد انتهاء الدوام لمزامنة الملفات الكبيرة ليلاً دون أي تدخل يدوي.
* **الملفات:** `lib/stats/bandwidth_schedule.go`, تحديث `lib/config/optionsconfiguration.go` (حقل `bandwidthSchedules` في الإعدادات), `lib/api/api_persistence.go`, واجهة الجدولة داخل تبويب `Sync DS Persistence / Bandwidth` في `settingsModalView.html`.

### الميزة 3: كاشف ومصلح تعارض المنافذ التلقائي (`Smart Port Conflict Detector & Auto-Failover`)
* **ماذا تفعل؟**
  تُوسّع أداة [`lib/diagnostics`](lib/diagnostics) و`sync-ds doctor` ومؤشر الشبكة في الواجهة لاكتشاف سبب تعذّر ربط المنافذ الأساسية (`8384`, `22000`, `21027`) بدقة على أي جهاز Windows عبر استعلام جدول اتصالات النظام والعملية المالكة (`PID` + اسم البرنامج مثل IIS / Docker / تطبيق محلي أو نطاق `winnat / Hyper-V` المحجوز):
  - تعرض اسم العملية ورقمها التي تحجز المنفذ.
  - توفر إجراءً فورياً بنقرة واحدة في الواجهة والـ CLI (`انتقال تلقائي لمنفذ آمن متاح` مثل `8385` أو `22001` مع تحديث قاعدة جدار الحماية وتحديث اختصار شريط المهام تلقائياً).
* **الفائدة العملية للمستخدم:** تحل أشهر مشكلة تواجه المستخدمين عند تثبيت Sync DS على أجهزة عمل أو خوادم فيها برامج تستخدم المنفذ `8384` أو `22000` أو بعد تحديثات Windows Hyper-V.
* **الملفات:** `lib/diagnostics/ports_windows.go`, `lib/diagnostics/ports_others.go`, تحديث `lib/diagnostics/doctor.go`, نقطة `GET /rest/syncds/ports/diagnose` و`POST /rest/syncds/ports/resolve-gui` في `lib/api/syncds_routes.go`.

### الميزة 4: مراقب مساحة القرص الذكي ومنظّف الإصدارات المؤرشفة (`Smart Disk Guard & Versions Pruner`)
* **ماذا تفعل؟**
  تضيف طبقة حماية استباقية للأقراص في [`lib/diagnostics/diskguard.go`](lib/diagnostics/diskguard.go):
  - تحسب بدقة المساحة الحرة على كل قرص يستضيف مجلدات Sync DS، وإجمالي المساحة المستهلكة فعلياً داخل `.stversions` وملفات `.sync-conflict-*` لكل مجلد.
  - تعرض تنبيهات استباقية مبكرة (تحذير عند `< 10%` أو `< 5 GiB`، وحماية حرجة قبل الوصول لحد `minDiskFree` بإمكانية الإيقاف المؤقت الوقائي لتجنب امتلاء قرص النظام).
  - توفر تنظيفاً انتقائياً آمناً (مثال: *"حذف النسخ المؤرشفة `.stversions` الأقدم من 30 يوماً مع الإبقاء التام على جميع الملفات الأصلية"*).
* **الفائدة العملية للمستخدم:** تمنع توقف الخادم أو امتلاء القرص فجأة بسبب تضخم مجلدات `.stversions` أو تكدّس ملفات التعارض على أجهزة الفروع.
* **الملفات:** `lib/diagnostics/diskguard.go`, `lib/diagnostics/diskguard_test.go`, نقاط `GET /rest/syncds/storage/health` و`POST /rest/syncds/storage/prune` في `lib/api/syncds_routes.go`, وبطاقة مرئية في لوحة الإحصائيات/الأدوات.

---

## القسم الرابع: التوثيق والتعريب والبناء النهائي (المرحلة 4)

**Files:**
- Modify: `gui/default/assets/lang/lang-ar.json`, `gui/default/assets/lang/lang-en.json`, `gui/default/index.html`, `script/publish_release.ps1`, `README.md`

**Checklist التنفيذ عند البدء بعد الموافقة:**
- [ ] تحديث مفاتيح الترجمة العربية RTL والإنجليزية لجميع عناصر الخدمة المحسّنة وأيقونة شريط المهام والميزات الأربع.
- [ ] إعادة توليد الأصول المدمجة (`go run build.go assets`).
- [ ] اجتياز `go vet ./...` وجميع حزم الاختبارات (`./lib/osutil/...`, `./lib/tray/...`, `./lib/diagnostics/...`, `./lib/stats/...`, `./lib/backup/...`, `./lib/api/...`, `./cmd/syncthing/...`).
- [ ] اختبار عملي حي لخدمة Windows (تشغيل/إصلاح + UAC من جلسة غير مرفوعة + أيقونة `sync-ds.exe tray` وقائمتها وإشعاراتها).
- [ ] تجهيز وبناء وتوقيع ونشر الإصدار الرسمي `v3.1.0-ds.1` عند طلب المستخدم.
