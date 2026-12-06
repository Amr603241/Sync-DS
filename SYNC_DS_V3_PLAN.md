# Sync DS v3.0 — خطة إعادة الهيكلة والتطوير الشاملة (Refactor & Evolution Plan)

> **الحالة:** مسودة هندسية معتمدة للمراجعة قبل التنفيذ (لا تعديلات برمجية منفذة حتى الاعتماد).  
> **النطاق:** إعادة هيكلة الواجهة والخلفية (`Clean / Hexagonal Architecture`)، تحسين الأداء والاستقرار (خاصة التحديث الذاتي على خدمة Windows)، ميزات إنتاجية الجيل الثالث، وضمان الجودة الشامل.  
> **المعيار الأساسي:** التوافق الكامل مع `go run build.go assets`، العمل دون أدوات Node Bundling في الواجهة، والحفاظ التام على التوافقية العكسية لواجهة Syncthing API والترجمة العربية `RTL` (`lang-ar.json` / `lang-en.json`).

---

## القيود العامة ومعايير المراجعة (Global Constraints & Review Focus)

1. **التوافقية المعمارية في الواجهة:** تعتمد واجهة Sync DS على `AngularJS 1.x` + `Bootstrap 3` مضمّنة عبر `go run build.go assets` (`lib/api/auto/gui.files.go`)؛ لذلك يُحظر إدخال أدوات تجميع مثل Webpack/Vite، وتُضاف الوحدات الجديدة كملفات `<script>` قياسية داخل `gui/default/syncthing/syncds/`.
2. **فصل التبعيات في الخلفية (Dependency Rule):** طبقاً لنمط العمارة السداسية (`Hexagonal / Clean Architecture`)، يظل منطق الأعمال (`lib/backup`، `lib/stats`، `lib/osutil`، والوحدة الجديدة `lib/conflicts`) مستقلاً عن `net/http`، وتبقى طبقة `lib/api/` محوّلات خفيفة (`Thin HTTP Adapters`).
3. **أمان الترقية والتخزين:** عدم طباعة أو تخزين مفاتيح التوقيع الخاصة في المستودع؛ الترقية على Windows يجب أن تتجنب تعليق الخدمة (`SyncDS`) أو ترك ملفات `.old` مقفلة، مع الحفاظ على التحقق الإلزامي بتوقيع ECDSA وبصمة `SHA256SUMS`.
4. **بؤر المخاطر الرئيسية التي ستُغطى بالاختبارات قبل التسليم:**
   - فشل إعادة تشغيل خدمة Windows `SyncDS` بعد الترقية لأن `Execute()` يرجع رمز خروج `0` لـ SCM.
   - قفل ملف `sync-ds.exe.old` لحظة إعادة التسمية على Windows بسبب مضادات الفيروسات أو مقابض العمليات الفرعية.
   - ازدواجية أنماط التجاهل أو فقدان سطور `.stignore` الحالية عند تطبيق `Smart Ignore Presets`.
   - مشاركة مجلد بالخطأ عبر حزمة الدعوة الموسّعة `STINV1` دون تأكيد صريح من المستخدم المستقبل.
   - انقطاع تدفق الأحداث أو تسريب المؤقتات (`setInterval` / Goroutines) عند إغلاق النوافذ أو تبديل التبويب (`visibilitychange`).

---

## المحور الأول: إعادة هيكلة الكود والملفات المتضخمة (Codebase Refactoring & Clean Architecture)

### 1.1 تفكيك الواجهة الرسومية (`gui/default/`)

**الوضع المرصود حالياً:**
- [syncthingController.js](gui/default/syncthing/core/syncthingController.js) بلغ **`5,100` سطر** (تتكدس ميزات Sync DS بين الأسطر `4180–5085` وأول 150 سطراً).
- [overrides.css](gui/default/assets/css/overrides.css) بلغ **`2,435` سطر**.
- [index.html](gui/default/index.html) يحتوي شريط الأدوات الرئيسي والقوالب والملخص في ملف واحد متنامٍ.

**البنية المستهدفة في `gui/default/syncthing/syncds/`:**
إنشاء وحدة AngularJS فرعية `'syncthing.syncds'` تُحقن في `'syncthing'` داخل [app.js](gui/default/syncthing/app.js) و[syncthingController.js](gui/default/syncthing/core/syncthingController.js) وتُضمّن تلقائياً عبر `build.go assets`:

| الملف المقترح | المسؤولية الواحدة (`Single Responsibility`) | ما يُنقل إليه |
| :--- | :--- | :--- |
| `syncds/module.js` | تعريف وحدة `'syncthing.syncds'` وثوابت Sync DS المشتركة + `extractHttpErrorMessage`. | البداية التأسيسية المشتركة. |
| `syncds/backupService.js` | تصدير/معاينة/استعادة `.stbackup`، اللقطات المحلية، الجدولة التلقائية، واستيراد/تصدير أسطول الأجهزة `.syncds-devices.json`. | أسطر `~4180–4615` و`4795–4830` من `syncthingController.js`. |
| `syncds/inviteService.js` | توليد/نسخ/تحليل رمز الدعوة `STINV1` وحزم `Folder + Device` وبطاقات الاكتشاف (`LAN`/`WAN`/`Relay`). | دوال `localInvite`, `invitePaste`, `parseInvite` وحفظ الجهاز المقترن. |
| `syncds/securityLockService.js` | قفل الـ `Quick Lock PIN`، اعتراض `423 Locked`، إدارة عداد الخمول، واستدعاءات `/rest/noauth/lock` و`/rest/system/lock*`. | منطق `quickLock`, `quickLockForm`, ومؤقت الخمول. |
| `syncds/insightsService.js` | مدير التعارضات (`Conflict Manager`)، إحصائيات النقل ومخطط `SVG` (`Analytics`)، صحة الاتصال (`Diagnostics`)، سجل النشاط، ومركز الإشعارات. | أسطر `~4660–4745`, `4850–5100`. |
| `syncds/persistenceService.js` | إدارة وضع الخلفية (`SyncDS` Windows Service وAutoStart) وأوضاع السرعة (`Max Speed` / `Balanced` / `Eco`) وساعات الهدوء. | أسطر إدارة الخدمة والبروفايلات. |
| `syncds/telemetryHelpers.js` | حساب `folderETA` / `deviceETA` المنعّم (`EMA`) وقوالب المجلدات الذكية + قوالب `.stignore`. | دوال `folderETA`, `deviceETA`, `applyFolderTemplate`. |

**تفكيك الأنماط (`CSS Splitting`):**
- تقسيم [overrides.css](gui/default/assets/css/overrides.css) إلى:
  - `gui/default/assets/css/overrides.css` (الأنماط الأساسية، الثيمات، الشريط العلوي، البطاقات، الجداول، `RTL/Bidi`).
  - `gui/default/assets/css/syncds-features.css` (أنماط `Telemetry Strip`، شاشات القفل `Quick Lock`، مخطط `Analytics SVG`، شارات الاكتشاف، وقائمة الجوال السفلية).

**هدف القياس:** تقليص `syncthingController.js` إلى أقل من **`3,600` سطر** (تحسن ~30% فوري مع عزل تام لكل ميزة في ملف مستقل لا يتجاوز 250–350 سطراً).

---

### 1.2 تنظيم حزم Go الخلفية وأتمتة الإصدار المحلي (`lib/` و`script/`)

**الوضع المرصود حالياً:**
- تضم `lib/api/` ثمانية ملفات لميزات Sync DS (`api_backup.go`, `api_persistence.go`, `api_profiles.go`, `api_diagnostics.go`, `api_activity.go`, `api_lock.go`, `api_conflicts.go`, `api_analytics.go`) إلى جانب ملفات Core Syncthing، بينما منطق مسح التعارضات (`api_conflicts.go`) ومحلّل التشخيص (`api_diagnostics.go`) يحتويان منطق مجال (`Domain Logic`) مختلطاً مع `http.ResponseWriter`.
- مستودع GitHub يفرض قيد فوترة على GitHub Actions (`account is locked due to a billing issue`) مما يتطلب سكربت إصدار محلي موثوق بضغطة واحدة.

**الخطة المعمارية الخلفية:**
1. **استخراج منطق المجال النقي (`Pure Domain Packages`):**
   - إنشاء `lib/conflicts/` (`conflicts.go` + `conflicts_test.go`): استخراج `Scanner` و`Resolve()` (`delete_conflict` / `keep_conflict` + `inferOriginalFromConflict` + حماية `filepath.IsLocal` و`os.Root` حيث ينطبق) بعيداً عن HTTP.
   - إنشاء `lib/diagnostics/` (`device_health.go` + `device_health_test.go`): عزل حساب صحة الأجهزة والاتصالات (`LAN`/`WAN`/`Relay` وتقديرات التأخير) لتسهيل الاختبار المباشر دون `httptest`.
   - الإبقاء على `lib/backup/` و`lib/stats/` و`lib/osutil/` كحزم مجال مستقلة بالفعل.
2. **طبقة محوّلات موحدة في `lib/api/`:**
   - تسمية موحدة: `syncds_routes.go` (يسجّل جميع مسارات Sync DS عبر `(s *service) registerSyncDSRoutes(restMux *httprouter.Router)` بدلاً من بعثرتها وسط مسارات Syncthing في `api.go:295-345`).
   - الإبقاء على `api_backup.go`, `api_conflicts.go`, إلخ كـ `Thin HTTP Adapters` تستدعي حزم `lib/backup`, `lib/conflicts`, `lib/stats`, `lib/osutil`, `lib/diagnostics`.
3. **أداة الإصدار المحلي الموحدة (`script/publish_release.ps1`):**
   - بارامترات صريحة: `-Version` (مثل `v3.0.0-ds.1`)، `-KeyPath` أو متغير البيئة `$env:SYNC_DS_SIGNING_KEY` (بدون تضمين أي مفتاح في الكود)، `-Repo` (الافتراضي `Amr603241/Sync-DS`)، و`-DryRun`.
   - الخطوات الآلية داخل السكربت:
     1. تشغيل `go run build.go assets` ثم `go vet ./...` والاختبارات الأساسية.
     2. التحقق من مطابقة المفتاح الخاص للمفتاح العام [lib/upgrade/signingkey.pem](lib/upgrade/signingkey.pem) قبل البناء.
     3. بناء الأرشيفات الخمس (`windows-amd64`, `windows-arm64`, `linux-amd64`, `linux-arm64`, `darwin-arm64`).
     4. توقيع كل أرشيف بـ `go run -tags tools ./script/signrelease.go` داخل مجلد مرحلي (`dist-release/`) وليس في جذر المستودع.
     5. توليد `SHA256SUMS` بترميز `UTF-8` بدون `BOM` وبصيغة `LF`.
     6. إنشاء/تحديث الإصدار على GitHub عبر `gh release create` (أو `upload --clobber` إن وُجد)، ثم تنظيف المجلد المرحلي وإعادة بناء `sync-ds.exe` المحلي للمضيف `windows-amd64`.
   - إزالة أي بقايا سكربتات مؤقتة غير ضرورية من جذر المستودع والتحقق من نظافة `.gitignore`.

---

## المحور الثاني: تحسينات الأداء والاستقرار (Performance & Reliability Optimization)

### 2.1 تقليل استهلاك المعالج والذاكرة ودورات التحديث (Event-Driven & Visibility-Aware Polling)

**الوضع المرصود حالياً:**
- في `syncthingController.js:34`: `setInterval($scope.refresh, 10000)` يستعلم `/rest/system/status` و`/rest/system/discovery` و`/rest/system/connections` و`/rest/system/error` كل 10 ثوانٍ حتى عندما تكون نافذة المتصفح غير نشطة أو مصغّرة.
- استعلامات مثل `refreshLockStatus()` و`refreshBackupScheduleStatus()` تتكرر أثناء فتح الإعدادات وأحداث الخلفية.

**التحسينات المقررة:**
1. **تكييف التحديث حسب ظهور الصفحة (`Page Visibility API`):**
   - إيقاف/إبطاء `setInterval($scope.refresh)` من `10s` إلى `30s` (أو تعليقه مؤقتاً) عندما تكون `document.hidden === true`، مع تنفيذ تحديث فوري واحد فور عودة التبويب للتركيز (`visibilitychange`).
2. **الجلب عند الطلب والربط بالأحداث (`On-Demand + Event-Driven Invalidation`):**
   - ملفات التشخيص (`Diagnostics`)، سجل النشاط (`Activity`)، مدير التعارضات (`Conflicts`)، وإحصائيات النقل (`Analytics`) تُجلب **فقط** عند فتح نوافذها (`showModal`)، وتتحدّث تلقائياً فقط إذا كانت النافذة مفتوحة ووقع حدث ذو صلة في `Events` (`StateChanged`, `ItemFinished`, `DeviceConnected`, `DeviceDisconnected`, `ConfigSaved`).
   - نشر حدث مخصص أو إعادة استخدام `LocalIndexUpdated` / `ItemFinished` لتحديث شارة الإشعارات (`Notification Center`) بدون استعلامات دورية إضافية.
3. **تبسيط حساب الـ `Scope` وتنظيف الذاكرة في AngularJS:**
   - استبدال الدوال المكررة داخل `ng-repeat` (مثل إعادة فلترة القوائم في كل دورة `$digest`) بقيم مخزنة مؤقتاً تُحدّث عند تغيّر الفلتر أو وصول بيانات جديدة فقط، مع إلغاء مؤقت الخمول والمستمعين عند `$destroy`.
4. **ترشيد الذاكرة في الخلفية (`lib/stats/transfer_history.go`):**
   - تجنّب فك تشفير JSON بالكامل عند كل `Summary()` طالما البيانات محمّلة في الذاكرة (`h.loaded == true`)، وإضافة `BenchmarkTransferHistorySummary` و`BenchmarkConflictScan` للتحقق من عدم وجود تخصيصات زائدة في المسار الساخن.

---

### 2.2 التحديث الذاتي السلس أثناء العمل كخدمة Windows (`In-Place Self-Update on Windows Service`)

**المشكلة الجذرية المكتشفة عند الفحص ([service_windows.go:46-52](cmd/syncthing/service_windows.go#L46-L52)):**
عندما يعمل `sync-ds.exe` كخدمة Windows دائمة (`SyncDS`):
- تستدعي الواجهة `POST /rest/system/upgrade` → يبدّل `upgrade.To(rel)` الملف التنفيذي (`sync-ds.exe` → `sync-ds.exe.old`) ويرسل `svcutil.ExitUpgrade`.
- في `syncthingWindowsService.Execute()` يعيد الكود `return false, 0` (`svc.Stopped` بنجاح!).
- وبما أن الخروج برمز `0` يعني لإدارة خدمات Windows (`SCM`) أن الخدمة أُوقفت بشكل طبيعي، فإن `SCM` **لا يعيد تشغيل الخدمة إطلاقاً** (حتى مع وجود سياسات الاسترداد في `lib/osutil/service_windows.go:160`)، فتبقى الخدمة متوقفة تماماً بعد التحديث!

**الحل الهندسي المحكم:**
1. **مُنسّق إعادة التشغيل للخدمة (`sync-ds service restart-after-exit`):**
   - إضافة أمر فرعي مخفي/داخلي في `cmd/syncthing/service_windows.go`: عند انتهاء `runSyncthingApp(ctx)` بالحالة `svcutil.ExitUpgrade` أو `svcutil.ExitRestart` (وليس `svc.Stop` / `svc.Shutdown` من المستخدم):
     - إطلاق عملية مساعدة منفصلة من الملف التنفيذي الجديد (`CREATE_NO_WINDOW | DETACHED_PROCESS`) قبل خروج الخدمة، تنتظر تحوّل حالة خدمة `SyncDS` في SCM إلى `svc.Stopped` (بحد أقصى `30s`) ثم تستدعي `mgr.Service.Start()` تلقائياً وتخرج!
   - إضافة آلية احتياطية (`Fallback`): التأكد في `lib/osutil/service_windows.go` أثناء `Install` من تفعيل `RecoveryActionsOnNonCrashFailures(true)`، وعند استمرار فشل الاستبدال المباشر بسبب قفل الملف التنفيذي على Windows (`upgrade_supported.go:282-292`): إضافة إعادة محاولة ذكية (`Retry with exponential backoff`: 3 محاولات × 250ms) عند `os.Remove(old)` / `os.Rename(binary, old)`.
2. **تنظيف مخلفات الترقية (`Stale .old Cleanup`):**
   - عند إقلاع `sync-ds.exe` (`cmd/syncthing/main.go`)، محاولة حذف `<exePath>.old` بصمت وبشكل آمن إن كان موجوداً من ترقية سابقة (دون تعطيل الإقلاع لو تعذّر الحذف).
3. **حفظ وضع الترقية في الواجهة:**
   - تحديث شاشة الانتظار في الواجهة (`upgradingDialogView.html`) لتنبيه المستخدم بانتظار عودة الخدمة واستمرار التحقق الصحي (`/rest/noauth/health`) لمدة تصل إلى `45s` قبل إظهار خطأ اتصال.

---

## المحور الثالث: ميزات ذكية جديدة لرفع الإنتاجية (Next-Gen Sync DS Features)

### 3.1 التجاهل الذكي للملفات بنقرة واحدة (`Smart Ignore Presets`)

**موقع التنفيذ:** [editFolderModalView.html](gui/default/syncthing/folder/editFolderModalView.html#L247-L280) + `syncds/telemetryHelpers.js` + `lib/api/api_profiles.go` (أو ثابت مهيّأ في الواجهة مع دعم التخصيص).

**القوالب المعتمدة:**
1. **ملفات النظام المؤقتة (`OS System Junk`):** `Thumbs.db`, `desktop.ini`, `.DS_Store`, `._*`, `$RECYCLE.BIN`, `System Volume Information`.
2. **بيئات البرمجة والمشاريع (`Developer Build & Deps`):** `(?d)node_modules`, `.git`, `dist`, `build`, `target`, `__pycache__`, `*.pyc`, `bin`, `obj`, `.venv`.
3. **ملفات الأوفيس وقواعد البيانات المؤقتة (`Office Locks & Temp DBs`):** `~$*`, `*.tmp`, `*.lock`, `*.sqlite-wal`, `*.sqlite-shm`, `*.crdownload`, `*.part`.
4. **النسخ المتعارضة والوسائط المؤقتة (`Cache & Conflicts Guard`):** `*.bak`, `*.swp`, `.cache`.

**تجربة المستخدم (`UX`):**
- تظهر كبطاقات/رقائق (`Chips`) تفاعلية أعلى حقل `.stignore`:
  - النقر على أي قالب **يضيف فقط الأسطر غير الموجودة مسبقاً** مع تعليق تعريفي منظم (`// Preset: OS System Junk`) دون مسح قواعد المستخدم اليدوية.
  - عند إنشاء **مجلد جديد** (`editingFolderNew()`): السماح باختيار القوالب مسبقاً في التبويب ليتم تطبيقها آلياً عبر `POST /rest/db/ignores` فور نجاح حفظ المجلد الجديد.
  - زر **معاينة الفرق / تراجع سريع** قبل الحفظ النهائي لتفادي أي استبعاد غير مقصود.

---

### 3.2 حزمة الدعوة والمشاركة الموحّدة (`Folder + Device Quick Bundle`)

**التطوير على [lib/backup/invite.go](lib/backup/invite.go) و[lib/api/api_backup.go](lib/api/api_backup.go) و[idqrModalView.html](gui/default/syncthing/device/idqrModalView.html):**

1. **توسيع بنية `InviteToken` مع الحفاظ على التوافقية العكسية لـ `STINV1-`:**
   ```go
   type InviteFolderHint struct {
       ID    string `json:"id"`
       Label string `json:"label,omitempty"`
   }
   // إضافة حقل اختياري داخل InviteToken (Version يظل 1 أو يدعم v:1 مع folders اختيارية):
   Folders []InviteFolderHint `json:"f,omitempty"`
   ```
   - أي عميل قديم لا يقرأ `f` يستمر بالعمل بسلام (التوافقية العكسية مضمونة 100%).
2. **التدفق في نافذة عرض الهوية (`idqrModalView.html`):**
   - قسم اختياري قابل للطي داخل بطاقة `رمز الدعوة السريع`: **"تضمين مجلدات للمشاركة الفورية"** (قائمة اختيار متعددة للمجلدات المحلية).
   - عند تحديد مجلد أو أكثر، يُحدّث رمز `STINV1-...` فوراً ليحمل تلميح المجلدات (`f`).
3. **التدفق في الجهاز المستقبل (`editDeviceModalView.html`):**
   - عند لصق رمز الدعوة وتحليله via `POST /rest/system/invite/parse`، يعرض النظام مربع تأكيد واضح: **"هذا الرمز يقترح مشاركة المجلدات التالية: [...]"** مع مربعات اختيار تتيح قبول كل مجلد أو تعديله عند الحفظ (الأمان أولاً: عدم مشاركة مجلدات غير مرئية تلقائياً دون موافقة!).

---

### 3.3 لوحة تحكم مصغّرة للهاتف والتابلت (`Responsive Mobile Drawer & Touch Polish`)

**معايير `ui-ux-pro-max` و`web-design-guidelines`:**
- عند عرض الشاشة أقل من `768px` (`@media (max-width: 767px)`):
  1. **شريط تنقل سفلي ثابت (`Mobile Bottom Dock`)** بأهداف لمس لا تقل عن **`44×44px`** وتباعد آمن (`env(safe-area-inset-bottom)`):
     - أزرار سريعة: **المجلدات**، **الأجهزة**، **الإحصائيات**، **القفل/التعارضات**، و**القائمة الجانبية (`Drawer`)**.
  2. **قائمة جانبية منزلقة (`RTL/LTR-aware Slide Drawer`)** تضم: تبديل الثيم السريع، أوضاع السرعة، مركز الإشعارات، صحة الاتصال، والإعدادات، بدلاً من قائمة Bootstrap المنسدلة المزدحمة على الجوال.
  3. **بطاقات متجاوبة بلا تمرير أفقي (`Zero Horizontal Overflow`):** ضمان `overflow-x: hidden` وتكييف جداول `This Device` و`Conflict Manager` وبطاقات `Telemetry Strip` للعرض العمودي المريح.

---

## المحور الرابع: خطة الاختبارات الشاملة وضمان الجودة (`Quality Assurance & Verification`)

| المرحلة | الاختبارات المستهدفة | أمر التحقق |
| :--- | :--- | :--- |
| **1. تفكيك الخلفية (`Clean Architecture`)** | اختبارات وحدة لنطاق `lib/conflicts` (مسح `.sync-conflict-*`، منع `Zip-Slip`/traversal، استبدال ذري) و`lib/diagnostics`، واختبارات محوّلات `lib/api`. | `go test -count=1 ./lib/conflicts/... ./lib/diagnostics/... ./lib/api/...` |
| **2. استقرار خدمة Windows والترقية** | اختبار تكامل/وحدة لمنطق إعادة تشغيل `SyncDS` (`serviceRestartCommand` و`retryOnFileLock` في `lib/upgrade` و`cmd/syncthing`), واختبار حذف `.old` عند البدء. | `go test -count=1 ./lib/upgrade/... ./lib/osutil/... ./cmd/syncthing/...` |
| **3. حزم الدعوة الموسّعة (`STINV1 + Folders`)** | اختبارات `TestEncodeAndParseInviteWithFolders` واختبار التوافق العكسي مع رموز `STINV1` الخالية من المجلدات، واختبار حدود الحجم (`maxInviteBytes = 8KiB`). | `go test -count=1 ./lib/backup/... ./lib/api/...` |
| **4. الواجهة والتعريب (`GUI & i18n`)** | فحص صيغة JS لكل ملفات `gui/default/syncthing/syncds/*.js` و`syncthingController.js` و`app.js`، وفحص 100% تطابق المفاتيح بين `lang-en.json` و`lang-ar.json`. | `node --check ...` + Node i18n parity check |
| **5. الفحص البصري والتدقيق النهائي** | تضمين الأصول، التحقق الساكن، اختبار كل الحزم، بناء `sync-ds.exe`، وفحص لقطات شاشة الجوال (`390×844` RTL/LTR) وسطح المكتب. | `go run build.go assets && go vet ./... && go test -count=1 ./... (relevant) && go run build.go build sync-ds` |

---

## خارطة التنفيذ المرحلية المقترحة (`Phased Rollout`)

- **المرحلة A (إعادة الهيكلة وأتمتة الإصدار):** تقسيم `syncthingController.js` و`overrides.css` إلى `gui/default/syncthing/syncds/*` + استخراج `lib/conflicts` و`lib/diagnostics` + `syncds_routes.go` + إنشاء `script/publish_release.ps1` + التحقق الكامل من البناء والاختبارات.
- **المرحلة B (الأداء والاستقرار على Windows):** تقليص استعلامات الخلفية عبر `Visibility API` و`On-Demand/Event-Driven`، وإصلاح إعادة التشغيل التلقائي لخدمة `SyncDS` بعد الترقية مع إعادة محاولة استبدال `.old` وتنظيفه.
- **المرحلة C (الميزات الذكية وتجربة الجوال):** `Smart Ignore Presets`، حزمة الدعوة الموسّعة `Folder + Device Quick Bundle`، وقائمة الجوال المنزلقة وشريط الوصول السريع (`44px+`).
- **المرحلة D (الاختبار الشامل، التعريب، وإصدار `v3.0.0-ds.1`):** اختبارات نهاية-إلى-نهاية، التحقق البصري على سطح المكتب والجوال، وإصدار النسخة عبر `script/publish_release.ps1`.
