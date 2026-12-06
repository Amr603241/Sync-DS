# خطة التطوير الهندسية والتصميمية الشاملة — Syncthing

تحدد هذه الوثيقة خطة عمل تنفيذية مفصلة (Actionable Implementation Plan) لتحديث واجهة الويب (Web GUI) وإضافة ميزات التشغيل التلقائي عند الإقلاع والتشغيل الدائم المستمر في الخلفية على نظام Windows، مع الالتزام الكامل ببنية المشروع الحالية (`Go 1.26.2` + `AngularJS 1.x` + `Bootstrap 3` + `go run build.go`) ودون إضافة أي اعتماديات Node.js أو كسر أي مسار REST API قائم.

---

## نظرة معمارية سريعة على الوضع الحالي

- **الواجهة الأمامية (`gui/`):**
  - تعتمد على `gui/default/index.html` و`gui/default/syncthing/app.js` و`gui/default/syncthing/core/syncthingController.js` مع قوالب Bootstrap 3 مضمّنة داخل الثنائي عبر `go run build.go assets` (`lib/api/auto/gui.files.go`).
  - الثيمات الأربعة (`default`، `light`، `dark`، `black`) تعتمد على تجاوزات CSS منفصلة؛ حيث يستخدم `dark` و`black` قواعد `!important` بكثافة مع إزالة حدود التركيز (`outline: none !important`)، بينما يترك `light` تدرجات وحدود Bootstrap 3 القديمة، وتفتقر الواجهة إلى دعم الاتجاه RTL (`lang-ar.json` موجودة دون تفعيل `dir="rtl"`).
- **الخلفية والتحكم بالعملية (`cmd/syncthing/`, `lib/config/`, `lib/api/`):**
  - يمتلك Syncthing حالياً مراقباً ثنائي العملية في `cmd/syncthing/monitor.go` (`monitorMain`) يعيد تشغيل العملية الفرعية (`STMONITORED=yes`) عند الانهيار أو رمز الخروج `ExitRestart (3)` / `ExitUpgrade (4)`، لكنه يتوقف عند 4 أعطال خلال 60 ثانية (`restartLoopThreshold = 60s`)، ويتوقف نهائياً عند `POST /rest/system/shutdown` (`ExitSuccess = 0`) أو عند تسجيل خروج المستخدم في Windows.
  - مكتبة `golang.org/x/sys v0.50.0` متوفرة مسبقاً في `go.mod`، مما يتيح التعامل المباشر مع سجل Windows (`windows/registry`) وخدمات Windows (`windows/svc` و`windows/svc/mgr`) بدون اعتماديات خارجية جديدة.

---

## المحور الأول: خطة تطوير وتحسين الواجهة (Web GUI Modernization)

### الرؤية التصميمية ونظام التصميم (Design Tokens & Principles)
- **الهوية البصرية (Aesthetic Direction):** *Precision Telemetry Console* — لوحة تحكم تشغيلية هادئة وعالية الوضوح، تبرز حالة المزامنة والمعلومات الحرجة وتبتعد عن التزيين الزائد.
- **نظام الألوان (WCAG AA >= 4.5:1):**
  - **Light (`gui/light/assets/css/theme.css`):** خلفية `#F8FAFC`، أسطح البطاقات `#FFFFFF`، حدود `#E2E8F0`، نص أساسي `#0F172A`، نص ثانوي `#475569`، أزرق Syncthing الأساسي `#0882C8`، حالات دلالية (`#15803D` نجاح، `#B45309` تحذير، `#DC2626` خطر).
  - **Dark (`gui/dark/assets/css/theme.css`):** خلفية `#181A1F`، أسطح `#21252B`، ترويسات `#282C34`، حدود `#333945`، نص أساسي `#E2E8F0`، نص ثانوي `#94A3B8`، تمييز `#38BDF8`.
  - **Black / OLED (`gui/black/assets/css/theme.css`):** خلفية `#000000`، أسطح `#0D0F12`، ترويسات `#14181F`، حدود `#232933`، نص أساسي `#E5E7EB`، نص ثانوي `#9CA3AF`، تمييز `#38BDF8`.
  - **Default (`gui/default/assets/css/theme.css`):** يحافظ على التبديل التلقائي عبر `@media (prefers-color-scheme: dark/light)` بالربط المباشر مع ثيمي `dark` و`light` المحدّثين.
- **الخطوط والأرقام:** إبقاء `Raleway` للعناوين مع تحسين الأوزان والتباعد، وإضافة `font-variant-numeric: tabular-nums` للجداول ومعدلات الرفع/التنزيل ونسب الإنجاز لمنع اهتزاز الأرقام أثناء التحديث الحي، ودعم خطوط عربية واضحة في RTL.
- **إمكانية الوصول (a11y):** استبدال `outline: none !important` بتركيز واضح عبر `:focus-visible`، واحترام `@media (prefers-reduced-motion: reduce)`.

### مراحل التنفيذ للواجهة

#### المرحلة 1.1: تأسيس نظام المتغيرات الموحد (CSS Design Tokens) وتنظيف الثيمات
- **الملفات المستهدفة:**
  - `gui/default/assets/css/tokens.css` *(ملف جديد)*
  - `gui/default/index.html` *(إضافة `<link href="assets/css/tokens.css" rel="stylesheet"/>` قبل `overrides.css`)*
  - `gui/light/assets/css/theme.css`
  - `gui/dark/assets/css/theme.css`
  - `gui/black/assets/css/theme.css`
  - `gui/default/assets/css/theme.css`
- **التعديلات التقنية:**
  - تعريف متغيرات CSS قياسية في `tokens.css` (`--st-bg-canvas`, `--st-bg-surface`, `--st-bg-elevated`, `--st-border`, `--st-text-primary`, `--st-text-muted`, `--st-accent`, `--st-success`, `--st-warning`, `--st-danger`, `--st-radius-sm/md`, `--st-focus-ring`).
  - استبدال القيم الثابتة والـ `!important` المبعثرة في `dark/assets/css/theme.css` و`black/assets/css/theme.css` و`light/assets/css/theme.css` بتعيين قيم المتغيرات لكل ثيم فقط، مع إزالة `outline: none !important` وتوحيد حلقات التركيز `:focus-visible`.
- **التحقق والاختبار:**
  - تشغيل `go run build.go assets` ثم فتح الواجهة بالثيمات الأربعة (`default`, `light`, `dark`, `black`) والتحقق من تباين النصوص والأزرار وحقول الإدخال والتنقل بلوحة المفاتيح (`Tab`).

#### المرحلة 1.2: تحديث البطاقات (Panels) والجداول والأزرار والمسافات
- **الملفات المستهدفة:**
  - `gui/default/assets/css/overrides.css`
  - `gui/default/assets/css/tree.css`
  - `gui/default/index.html` *(تحديثات هيكلية طفيفة بدون المساس بتوجيهات `ng-*` أو `data-toggle`)*
- **التعديلات التقنية:**
  - إعادة تصميم `.panel` و`.panel-heading` و`.panel-footer` بزوايا متناسقة (`--st-radius-md`) وحدود رفيعة (`1px solid var(--st-border)`)، وتحويل شريط التقدم `.panel-progress` إلى شريط سفلي/علوي انسيابي عالي الوضوح.
  - تحويل `.panel-status` إلى شارة حالة حديثة (Status Pill) مع محاذاة Flexbox نظيفة بدلاً من الاعتماد المفرط على `pull-right`.
  - تحسين `.table-condensed` و`.table-striped`: زيادة الحشو المريح (`padding-block: 8px`)، تفعيل `font-variant-numeric: tabular-nums` للأعمدة الرقمية، وتوضيح التباين بين المفتاح (`th`) والقيمة (`td`).
  - توحيد شكل الأزرار (`.btn`, `.btn-default`, `.btn-primary`, `.btn-success`, `.btn-warning`, `.btn-danger`) وإزالة التدرجات القديمة في Bootstrap 3 (`bootstrap-theme` إن وُجدت تأثيراتها) عبر `overrides.css`.
  - تحسين أيقونات الاستقبال (`.reception-*`) في الوضع الداكن والأسود والفاتح لتتباين تلقائياً دون تشويه.
- **التحقق والاختبار:**
  - فحص عرض المجلدات والأجهزة (المطوية والمفتوحة) على شاشات Desktop (`1440px`) وTablet (`768px`) وMobile (`375px`) والتأكد من عمل قوائم `collapse` و`tooltip` و`popover` و`Fancytree` دون أخطاء في Console.

#### المرحلة 1.3: دعم الاتجاهين (RTL/LTR) وتحديث النوافذ المنبثقة (Modals) والإعدادات
- **الملفات المستهدفة:**
  - `gui/default/index.html`
  - `gui/default/assets/css/overrides.css`
  - `gui/default/syncthing/core/localeService.js`
  - `gui/default/syncthing/core/syncthingController.js`
  - `gui/default/syncthing/settings/settingsModalView.html`
  - `gui/default/syncthing/folder/editFolderModalView.html`
  - `gui/default/syncthing/device/editDeviceModalView.html`
- **التعديلات التقنية:**
  - تحديث `localeService.js` / `syncthingController.js` لضبط `document.documentElement.lang` و`document.documentElement.dir = 'rtl'` للغات RTL (`ar`, `fa`, `he-IL`, `ckb`) و`'ltr'` لبقية اللغات فور تغيير اللغة.
  - استبدال الخصائص الاتجاهية في `overrides.css` (`margin-left/right`, `padding-left/right`, `float: left/right`, `text-align: left/right`) بالخصائص المنطقية (`margin-inline-start/end`, `padding-inline-start/end`, `text-align: start/end`) حيثما أمكن، وإضافة قواعد `[dir="rtl"]` مساعدة لـ Bootstrap 3 (`nav-tabs`, `pull-right`, `dropdown-menu`, `panel-icon`).
  - تحسين تصميم التبويبات (`nav-tabs`) وحقول الإدخال (`.form-control`, `.checkbox`, `.input-group`) داخل `settingsModalView.html` وبقية الـ Modals مع الحفاظ الكامل على `ng-model` وأسماء الحقول المرتبطة بـ `$scope`.
- **التحقق والاختبار:**
  - التبديل بين اللغة الإنجليزية والعربية (`lang-ar.json`) والتأكد من انعكاس التخطيط بسلاسة في الشريط العلوي، قوائم المجلدات والأجهزة، ونافذة الإعدادات.

---

## المحور الثاني: ميزة التشغيل التلقائي عند إعادة تشغيل الجهاز (Auto-Start on Windows Boot)

### الاختيار التقني للآلية الأنسب على Windows
- **المقارنة الهندسية:**
  - `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`: يعمل في سياق المستخدم الحالي دون الحاجة لصلاحيات مسؤول (UAC)، يتكامل مباشرة مع صفحة "تطبيقات بدء التشغيل" (Startup Apps) في Windows Task Manager، ويسهل قراءته وتعديله وحذفه برمجياً عبر حزمة `golang.org/x/sys/windows/registry` الموجودة مسبقاً في `go.mod`.
  - *مجلد Startup:* يعتمد على إنشاء ملفات `.lnk` عبر COM/Shell مما يضيف تعقيداً بدون ميزة إضافية.
  - *Windows Task Scheduler:* مناسب للخلفية المتقدمة، لكن `HKCU\...\Run` أسرع وأنظف للتشغيل التلقائي للمستخدم، بينما تتكفل **خدمة Windows Service** (في المحور الثالث) بالتشغيل قبل تسجيل الدخول لمن يملك صلاحيات مسؤول.
- **الآلية المعتمدة:**
  - إدارة قيمة السجل تحت المفتاح `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` باسم قيمة فريد (مثل `Syncthing` أو `Syncthing-<shortID>` لتجنب تعارض النسخ المتعددة).
  - صيغة أمر التشغيل المخزنة: `"<AbsoluteExePath>" serve --no-console --no-browser` (مع تمرير `--home` / `--config` / `--data` تلقائياً إذا كانت ممررة عند التشغيل الحالي).
  - **مصدر الحقيقة (Source of Truth):** قراءة الحالة مباشرة من سجل Windows عند كل طلب API حتى تبقى الواجهة متطابقة تماماً مع أي تغيير يقوم به المستخدم من Windows Settings / Task Manager.

### نقاط التعديل والتفاصيل التقنية

#### المهمة 2.1: طبقة التجريد الخاصة بنظام التشغيل (`lib/osutil`) ومنع وميض الطرفية
- **الملفات المستهدفة:**
  - `lib/osutil/autostart.go` *(جديد — الواجهة المشتركة `AutoStartManager` و`AutoStartStatus`)*
  - `lib/osutil/autostart_windows.go` *(جديد — التنفيذ الفعلي عبر `golang.org/x/sys/windows/registry`)*
  - `lib/osutil/autostart_others.go` *(جديد — يُرجع `Supported: false` لغير Windows)*
  - `lib/osutil/autostart_windows_test.go` *(جديد — اختبارات وحدة باستخدام مفتاح سجل مؤقت/معزول أو mock)*
  - `cmd/syncthing/monitor.go` *(التأكد من إخفاء نافذة الكونسول للعملية الفرعية عند وجود `--no-console` / `HideConsole` عبر `SysProcAttr` في دالة مساعدة platform-specific)*
- **التعديلات التقنية في Go:**
  - تعريف واجهة صغيرة نظيفة وفق مبادئ `golang-pro`:
    - `Status(ctx context.Context) (AutoStartStatus, error)`
    - `SetEnabled(ctx context.Context, enabled bool, launchArgs []string) error`
  - بناء المسار التنفيذي باستخدام `os.Executable()` و`filepath.Clean` مع وضع علامات التنصيص للوقاية من المسارات التي تحتوي مسافات أو أحرفاً غير لاتينية.
  - في `cmd/syncthing/monitor.go`، إضافة خطاف `configureChildCmd(cmd, hideConsole)` (بملفي `childproc_windows.go` و`childproc_others.go`) يضبط `syscall.SysProcAttr{HideWindow: true}` عند تفعيل `--no-console` لمنع أي وميض طرفية عند إعادة التشغيل الذاتي.
- **التحقق والاختبار:**
  - `go test -race ./lib/osutil/...`
  - التحقق من كتابة وحذف قيمة السجل تحت مفتاح اختباري بدون أخطاء.

#### المهمة 2.2: نقاط نهاية REST API للتشغيل التلقائي (`lib/api`)
- **الملفات المستهدفة:**
  - `lib/api/api.go`
  - `lib/api/system_windows_handlers.go` *(أو معالج موحّد في `lib/api/api_persistence.go` يستند إلى `lib/osutil`)*
  - `lib/api/api_test.go`
- **التعديلات التقنية في Go:**
  - إضافة المسارات تحت `restMux` (محمية تلقائياً بـ Auth + CSRF):
    - `GET /rest/system/autostart`: يعيد JSON `{ "supported": bool, "enabled": bool, "command": string, "scope": "hkcu_run" }`.
    - `POST /rest/system/autostart`: يستقبل `{ "enabled": bool }`، يستدعي `osutil.SetAutoStart(...)` مع مسار التنفيذ الحالي و`--no-console --no-browser`، ويعيد الحالة المحدّثة أو رمز خطأ واضح (`400`/`501`/`500`).
  - تحديث `getSystemStatus` في `lib/api/api.go` لإضافة حقل `"platform": runtime.GOOS` وحقل `"autoStartSupported": true/false` لتسهيل عرض الخيار في الواجهة فقط على الأنظمة المدعومة.
- **التحقق والاختبار:**
  - اختبارات `httptest` في `lib/api/` للتحقق من `GET`/`POST /rest/system/autostart` وتمرير صلاحيات CSRF/Auth.

#### المهمة 2.3: واجهة تفعيل/تعطيل التشغيل التلقائي في الإعدادات (GUI)
- **الملفات المستهدفة:**
  - `gui/default/syncthing/settings/settingsModalView.html`
  - `gui/default/syncthing/core/syncthingController.js`
  - `gui/default/assets/lang/lang-en.json` و`gui/default/assets/lang/lang-ar.json` *(إضافة مفاتيح الترجمة الجديدة إن لزم)*
- **التعديلات التقنية في HTML/JS:**
  - في `syncthingController.js`:
    - داخل `$scope.showSettings()` جلب حالة `/rest/system/autostart` وتخزينها في `$scope.tmpSystemPersistence.autoStart` (مع نسخة مرجعية للمقارنة في `settingsModified()` أو تطبيق مباشر مع حفظ واضح).
    - عند الحفظ (`saveSettings`) أو عبر مفتاح تبديل مباشر (Toggle) مع مؤشر تحميل ورسالة نجاح/خطأ، استدعاء `$http.post(urlbase + '/system/autostart', { enabled: ... })`.
  - في `settingsModalView.html`:
    - إضافة قسم واضح داخل تبويب `#settings-general` (أو تبويب `#settings-system` مخصص) يظهر فقط عندما `systemPersistence.autoStart.supported` صحيح، يحتوي على Checkbox/Switch لـ **"Start automatically when Windows boots"** مع نص توضيحي للأمر المستخدم (`--no-console --no-browser`).
- **التحقق والاختبار:**
  - `go run build.go assets` ثم `go run build.go build`، فتح الإعدادات وتفعيل الخيار، ثم التحقق من وجود المفتاح في `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` عبر PowerShell، ثم تعطيله والتحقق من حذفه.

---

## المحور الثالث: ميزة التشغيل الدائم والمستمر في الخلفية (Always-On / Persistent Background Daemon)

### التصميم المعماري للاستمرارية (3 طبقات حماية)
1. **منع الإغلاق العرضي وحماية الجلسة (Always-On Shutdown Guard):**
   - إضافة خيار في الإعدادات `OptionsConfiguration.AlwaysOnMode` (XML/JSON)؛ عند تفعيله:
     - لا يكفي استدعاء `POST /rest/system/shutdown` العادي لإيقاف العملية؛ بل يتطلب معاملاً صريحاً `?force=true` وتأكيداً مضاعفاً في الواجهة (أو يكتفي بإعادة التشغيل بدلاً من الإيقاف التام حسب السياسة المختارة).
     - ربط `StartBrowser: false` تلقائياً عند إعادة التشغيل الداخلي (`STRESTART=yes` هو السلوك القائم، ونؤكده في وضع Always-On).
2. **المراقب الذاتي المحسّن وWatchdog (`cmd/syncthing/monitor.go`):**
   - **معالجة التعطل المفاجئ بدون توقف دائم:** استبدال الإنهاء القاسي بعد 4 أعطال خلال 60 ثانية بآلية **Exponential Backoff** (`1s -> 2s -> 5s -> 15s -> 30s -> 60s` كحد أقصى) في وضع `AlwaysOn`، مع إعادة ضبط العداد إذا استمرت العملية بالعمل أكثر من 5 دقائق.
   - **Health Watchdog (مراقبة التجمد/Deadlock):** إطلاق Goroutine خفيفة داخل `monitorMain()` (تستخدم `context.Context` و`time.Ticker`) تفحص صحة العملية الفرعية دورياً (عبر فحص أنبوب/ملف نبض أو HTTP `GET /rest/noauth/health` على عنوان GUI مع مهلة قصيرة)؛ إذا فشل الفحص لـ 3 محاولات متتالية رغم بقاء PID حياً، يقوم المراقب بإرسال إشارة إنهاء ثم إعادة تشغيل العملية الفرعية فوراً.
3. **خدمة ويندوز الأصلية (Native Windows Service — `golang.org/x/sys/windows/svc`):**
   - لحل مشكلة توقف العملية عند **تسجيل الخروج (Logoff)** أو العمل قبل تسجيل الدخول:
     - إضافة أوامر فرعية جديدة في CLI: `syncthing service install | uninstall | start | stop | status | run`.
     - عند التشغيل عبر Windows Service Control Manager (SCM)، يلتقط `svc.IsWindowsService()` التشغيل تلقائياً وينفذ Handler الخدمة (`Execute`) الذي يشغّل `syncthingMain()` داخلياً بدون فتح متصفح (`NoBrowser = true`) وبدون كونسول (`HideConsole = true`).
     - عند التثبيت (`service install`): ضبط الخدمة على `StartAutomatic` + `DelayedAutoStart: true` + إعداد **Service Recovery Actions** (`Restart` بعد 5 ثوانٍ في الفشل الأول والثاني واللاحق) عبر `mgr.Service.SetRecoveryActions`.
     - **ملاحظة الصلاحيات (UAC):** تعديل خدمات SCM يتطلب صلاحيات Administrator؛ لذا إذا طُلبت إدارة الخدمة من الواجهة والعملية غير مرفوعة الصلاحيات، يُطلق الواجهة/الخلفية طلب رفع صلاحيات `ShellExecuteW("runas", exePath, "service install ...")` أو تعرض إرشاداً واضحاً للمستخدم، مع إتاحة وضع **Background Watchdog** للمستخدم العادي بدون Administrator.

### نقاط التعديل والتفاصيل التقنية

#### المهمة 3.1: إعدادات التكوين وخيارات التشغيل الدائم (`lib/config` و`lib/syncthing`)
- **الملفات المستهدفة:**
  - `lib/config/optionsconfiguration.go`
  - `lib/config/config_test.go`
  - `lib/api/api.go` (`postSystemShutdown`, `getHealth`)
- **التعديلات التقنية في Go:**
  - إضافة الحقل `AlwaysOnMode bool` (`json:"alwaysOnMode" xml:"alwaysOnMode" default:"false"`) في `OptionsConfiguration`.
  - في `postSystemShutdown` بملف `lib/api/api.go`: التحقق من `s.cfg.Options().AlwaysOnMode`؛ إذا كان مفعّلاً ولم يُمرّر `?force=true`، يتم إرجاع `409 Conflict` مع رسالة JSON واضحة (`{"error": "always-on mode is active; pass force=true to shut down"}`).
- **التحقق والاختبار:**
  - اختبار قراءة/كتابة `alwaysOnMode` في `lib/config/config_test.go`.
  - اختبار `POST /rest/system/shutdown` مع وبدون `?force=true` في `lib/api/api_test.go`.

#### المهمة 3.2: تحسين المراقب (`monitorMain`) وإضافة Watchdog الصحي
- **الملفات المستهدفة:**
  - `cmd/syncthing/monitor.go`
  - `cmd/syncthing/monitor_test.go`
  - `cmd/syncthing/watchdog.go` *(جديد)*
  - `cmd/syncthing/childproc_windows.go` و`cmd/syncthing/childproc_others.go` *(جديد)*
- **التعديلات التقنية في Go:**
  - إضافة دالة حساب تأخير إعادة التشغيل التدريجي `nextBackoff(attempt int) time.Duration` مع حد أقصى `60s` وإعادة ضبط بعد استقرار العملية.
  - إضافة `startHealthWatchdog(ctx context.Context, healthURL string, onUnhealthy func())` بفاصل فحص مثلاً كل `30s` ومهلة `5s`، تُشغّل فقط عند تفعيل وضع التشغيل الدائم وبعد فترة سماح بدء التشغيل الأولي (`gracePeriod = 45s`).
  - تمرير حالة `AlwaysOn` عبر قراءة `cfg.Options().AlwaysOnMode` أو علم `--always-on` في `serveCmd` (`cmd/syncthing/main.go`).
- **التحقق والاختبار:**
  - اختبارات table-driven في `cmd/syncthing/monitor_test.go` لـ `nextBackoff` وسلوك الـ Watchdog عند فشل `/rest/noauth/health` المتكرر (`httptest.Server`).
  - تشغيل `go test -race ./cmd/syncthing/...`.

#### المهمة 3.3: دعم خدمة Windows الأصلية (`Windows Service`)
- **الملفات المستهدفة:**
  - `lib/osutil/service.go` *(جديد — أنواع وحالات الخدمة `ServiceStatus`, `ServiceManager`)*
  - `lib/osutil/service_windows.go` *(جديد — `golang.org/x/sys/windows/svc` و`mgr` + `SetRecoveryActions` + فحص `IsElevated` + مساعد UAC)*
  - `lib/osutil/service_others.go` *(جديد — `Supported: false`)*
  - `cmd/syncthing/service.go` *(جديد — أوامر Kong: `service install/uninstall/start/stop/status`)*
  - `cmd/syncthing/service_windows.go` و`cmd/syncthing/service_others.go` *(جديد — الكشف التلقائي `svc.IsWindowsService()` في `serveCmd.Run()` وتشغيل حلقة SCM)*
  - `cmd/syncthing/main.go` *(تسجيل `Service serviceCmd` في `CLI`)*
- **التعديلات التقنية في Go:**
  - تعريف `syncthingService` المنفّذ لواجهة `svc.Handler` (`Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status)`):
    - يرسل `svc.StartPending` -> يشغّل `syncthingMain` (أو خدمة داخلية مرتبطة بـ `context`) -> يرسل `svc.Running` مع قبول `svc.Stop` و`svc.Shutdown`.
    - عند استلام `svc.Stop` أو `svc.Shutdown` من Windows، يستدعي `app.Stop(svcutil.ExitSuccess)` وينتظر الخروج النظيف ثم يرسل `svc.Stopped`.
  - تثبيت الخدمة يمرر المسار الصريح لمجلد البيانات والإعدادات الحالي (`--home=...` أو `--config=... --data=...`) لأن حساب `LocalSystem` له مجلد ملف تعريف مختلف عن المستخدم الحالي! *(نقطة حرجة جداً في Windows لضمان عدم فقدان المجلدات والإعدادات عند التحويل لخدمة)*.
- **التحقق والاختبار:**
  - التحقق من تجميع الكود على Windows: `go build ./cmd/syncthing` و`go test -race ./lib/osutil/...`.
  - اختبار يدوي (بصلاحيات Administrator): `syncthing.exe service install` -> `service start` -> `service status` -> التحقق من عمل الواجهة بعد تسجيل الخروج، ثم `service stop` و`service uninstall`.

#### المهمة 3.4: واجهة التحكم والمراقبة للتشغيل الدائم وإدارة الخدمة (API + GUI)
- **الملفات المستهدفة:**
  - `lib/api/api.go` *(تسجيل `GET /rest/system/daemon` و`POST /rest/system/daemon`)*
  - `lib/api/api_persistence.go` *(جديد — معالجات API الموحدة لحالة الـ Daemon والخدمة)*
  - `gui/default/index.html` *(مؤشر الحالة الدائمة في شريط التنقل أو بطاقة `This Device` + تنبيه عند الضغط على `Shut Down` في وضع Always-On)*
  - `gui/default/syncthing/settings/settingsModalView.html` *(قسم/تبويب Background & Always-On: تفعيل Always-On + أزرار إدارة Windows Service)*
  - `gui/default/syncthing/core/syncthingController.js` *(استدعاء `/rest/system/daemon`، تحديث الحالة الدورية، ودعم حوار تأكيد الإيقاف القسري)*
  - `gui/default/syncthing/core/shutdownConfirmDialogView.html` *(جديد أو مدمج — تأكيد الإغلاق القسري عند تفعيل Always-On)*
- **التعديلات التقنية في HTML/JS:**
  - إضافة شارة حالة واضحة في الشريط العلوي أو جدول `This Device` توضح وضع التشغيل الحالي:
    - `Windows Service (Active)` / `Background Watchdog (Always-On)` / `Standard Session`.
  - زر تحكم سريع في قائمة `Actions` أو داخل الإعدادات لتبديل وضع **Always-On** وإدارة خدمة Windows (`Install & Start Service` / `Stop & Uninstall Service`) مع عرض حالة الصلاحيات (UAC) بوضوح.
  - عند النقر على `Shut Down` في قائمة `Actions` أثناء تفعيل `alwaysOnMode`: إظهار نافذة تأكيد تشرح أن الوضع الدائم مفعّل، مع خيار **"Force Shut Down"** يرسل `POST /rest/system/shutdown?force=true`.
- **التحقق والاختبار:**
  - `go run build.go assets`
  - فحص المؤشر في الشريط العلوي وجدول `This Device` بالثيمات الأربعة، واختبار تبديل `Always-On` ومحاولة `Shut Down` للتأكد من عمل الحماية.

---

## خطة التحقق النهائي والتوافق مع نظام البناء

بعد إتمام كل محور (وبعد إتمام المشروع كاملاً)، يتم التحقق عبر الأوامر القياسية للمشروع:
1. **إعادة توليد الأصول المدمجة:**
   `go run build.go assets`
2. **فحص الكود والأنواع والسباقات (Go Vet / Lint / Race Tests):**
   - `go vet ./...`
   - `golangci-lint run` *(إن كان مثبتاً في البيئة)*
   - `go test -race ./lib/config/... ./lib/api/... ./lib/osutil/... ./cmd/syncthing/...`
3. **البناء الكامل للمشروع:**
   - `go run build.go build` (والتحقق من إنتاج `syncthing.exe` وعمله مع `--no-console --no-browser`).

---

**الحالة الحالية:** بانتظار موافقتك للبدء بتنفيذ المرحلة الأولى أو تعديل أي بند في الخطة.
