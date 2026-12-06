# خطة التطوير والتحسينات المتكاملة: **Sync DS v2.1 — فضاء البيانات (Data Space)**

> **حالة المستند:** خطة هندسية وتصميمية معتمدة للمراجعة قبل التنفيذ (لم يتم تعديل أي ملف برمجي بعد)  
> **المنتج:** **Sync DS** (`sync-ds.exe` — عمرو الميدان / فضاء البيانات)  
> **المستودع الرسمي للتحديثات:** `https://github.com/amr603241/Sync-DS`  
> **المهارات المفعّلة للخطة:** `frontend-design`, `web-design-guidelines`, `ui-ux-pro-max`, `golang-pro`, `golang-security`, `golang-cli`, `golang-performance`, `golang-testing`, `golang-troubleshooting`, `protobuf`

---

## حالة الوضع الراهن المرصودة في المشروع
بعد فحص ملفات المستودع الحالية في مساحة العمل:
- **الواجهة والتصميم (`gui/default/`):**
  - لوحة التحكم تحتوي على الشريط العلوي (`index.html`), شريط الملخص (`.st-telemetry-strip`), بطاقات المجلدات والأجهزة بالفلاتر، ونافذة إنشاء مجلد (`editFolderModalView.html`) التي لا تضم بعد قوالب إعداد سريعة أو مشاركة فورية داخل تبويب `General`.
  - نوافذ الترقية (`upgradeModalView.html` و`majorUpgradeModalView.html`) لا تزال تحتوي على رابط ملاحظات الإصدار القديم الخاص بـ `syncthing/syncthing`, و`getSystemUpgrade` في `lib/api/api.go` يُرجع `running` و`latest` فقط دون `releaseNotes` أو تاريخ النشر.
  - عرض التقدم داخل بطاقات المجلدات والأجهزة يعرض النسبة والبايت المتبقي دون حساب **الوقت التقديري لانتهاء المزامنة (`ETA`)**.
- **النسخ الاحتياطي (`lib/backup/` و`lib/api/api_backup.go`):**
  - يدعم التصدير اليدوي (`.zip` و`.stbackup` مشفّر AES-256-GCM) واللقطات عند تغيّر الإعدادات ونسخ أسطول الأجهزة (`Roster`)، لكنه لا يشمل جدولة دورية تلقائية (يومية/أسبوعية) إلى مجلد خارجي أو مزامن يحدده المستخدم.
- **الأمان والتعارضات والإحصائيات (`lib/api/`, `lib/model/`, `internal/db/`):**
  - منطق تعارضات Syncthing (`folder_sendrecv.go`) ينشئ ملفات `.sync-conflict-YYYYMMDD-HHMMSS-<dev>.<ext>` ولكن لا توجد واجهة مركزية أو API لجردها ومقارنتها وحلها عبر جميع المجلدات.
  - `lib/api/api_auth.go` يدير جلسات الدخول عبر `tokenCookieManager` و`miscDB` (`internal/db`), لكنه لا يدعم قفل الواجهة السريع بـ **PIN** أو القفل التلقائي بعد الخمول.
  - `miscDB` (`db.Typed`) متاح ومحقون في `api.service`, ويمكن استخدامه لتسجيل إحصائيات النقل اليومية دون أي تبعيات ثقيلة.
- **خدمة Windows والـ CLI (`cmd/syncthing/service.go`):**
  - `serviceDirArgs()` يحفظ المسارات لكنه لا يوفّر علم `--home` صريحاً على `service install` أو تحذيراً ذكياً عند التشغيل كمسؤول Admin بمجلد `LocalAppData` مختلف عن المستخدم، كما يفتقر الـ CLI لأمر `doctor` شامل لصحة النظام.

---

## المراحل التنفيذية المرتبة (4 مراحل منضبطة)

### المرحلة 1: تحسينات تجربة المستخدم، القوالب الذكية، ومركز الإشعارات (المحور 1)

#### 1.1 بطاقات المجلدات والأجهزة المطوّرة + حساب `ETA` الحي
- **التفاصيل المعمارية:**
  - إضافة تتبّع سرعة النقل اللحظية لكل مجلد وجهاز باستخدام متوسط متحرك أسي (EMA Smoothing) في `syncthingController.js` لحساب `transferETA(needBytes, rateBps)` بصيغة مقروءة بالعربية والإنجليزية (مثل: `~2 د 15 ث` أو `< 1 د`) عندما يكون المجلد أو الجهاز في حالة `syncing`.
  - إظهار شريط التقدم المتدرج تحت البطاقة بوضوح أكبر (`height` وحركة هادئة) مع عرض **المتبقي + ETA** في سطر الحالة، وإضافة أزرار إجراءات سريعة مرتبة داخل البطاقة (`فحص الآن`، `إيقاف/استئناف`، `تعارضات` عند وجودها، `تشخيص` للأجهزة).
- **الملفات المستهدفة:**
  - `gui/default/index.html`
  - `gui/default/syncthing/core/syncthingController.js`
  - `gui/default/assets/css/overrides.css`
  - `gui/default/assets/lang/lang-en.json` و`lang-ar.json`

#### 1.2 قوالب إنشاء المجلد الذكية والمشاركة الفورية (`Smart Folder Templates & Quick Share`)
- **التفاصيل المعمارية:**
  - عند إضافة مجلد جديد (`!editingFolderExisting()` و`!editingFolderDefaults()`), عرض 3 بطاقات قوالب تفاعلية أعلى تبويب `General` في `editFolderModalView.html`:
    1. **مزامنة ثنائية متكاملة (`sync-both`):** نوع `sendreceive`، مراقبة فورية مفعّلة، حفظ نسخ بسيطة تلقائياً.
    2. **نسخ احتياطي أحادي الاتجاه (`backup-send`):** نوع `sendonly`، تفعيل مراقب التغييرات + فترة فحص متوازنة.
    3. **استقبال ومشاهدة فقط (`mirror-receive`):** نوع `receiveonly`، مناسب للأجهزة التابعة أو الشاشات.
  - إضافة قسم **مشاركة سريعة مع الأجهزة** مباشرة أسفل الحقول الأساسية داخل نفس تبويب الإضافة (استخدام `currentSharing.unrelated` و`currentSharing.selected`) مع مربعات اختيار واضحة دون إجبار المستخدم على الانتقال إلى تبويب `Sharing`.
- **الملفات المستهدفة:**
  - `gui/default/syncthing/folder/editFolderModalView.html`
  - `gui/default/syncthing/core/syncthingController.js`
  - `gui/default/assets/css/overrides.css`
  - `gui/default/assets/lang/lang-en.json` و`lang-ar.json`

#### 1.3 مركز الإشعارات المدمج (`Unified Notification Center`)
- **التفاصيل المعمارية:**
  - إضافة أيقونة جرس في الشريط العلوي (`index.html`) بشارة رقمية `badge` حيّة (`aria-live="polite"`) تجمع:
    - الأجهزة المعلقة (`pendingDevices`) والمجلدات المعلقة (`pendingFolders`) مع أزرار قبول/تجاهل سريعة.
    - إشعارات حالة النسخ الاحتياطي المجدول (`scheduledBackupStatus`), التنبيهات النشطة (`errorList()`, `fsWatcherErrorMap()`), وتوافر تحديث جديد (`upgradeInfo`).
  - إمكانية فتح قائمة منسدلة أو نافذة مركزية (`notificationCenterModalView.html`) لعرض الكل أو الانتقال المباشر لحل أي تنبيه.
- **الملفات المستهدفة:**
  - `gui/default/index.html`
  - `gui/default/syncthing/core/notificationCenterModalView.html` *(جديد)*
  - `gui/default/syncthing/core/syncthingController.js`
  - `gui/default/assets/css/overrides.css`
  - `gui/default/assets/lang/lang-en.json` و`lang-ar.json`

- **التحقق للمرحلة 1:** `node --check`, فحص تطابق JSON (`lang-en`/`lang-ar`), و`go run build.go assets`.

---

### المرحلة 2: النسخ الاحتياطي المجدول ومركز التحديث داخل التطبيق (المحور 2)

#### 2.1 النسخ الاحتياطي التلقائي المجدول (`Scheduled Auto-Backup`)
- **التفاصيل المعمارية:**
  - إضافة خيارات التكوين في `lib/config/optionsconfiguration.go`:
    - `ScheduledBackupEnabled bool` (`default:"false"`)
    - `ScheduledBackupInterval string` (`"daily"` | `"weekly"`, `default:"daily"`)
    - `ScheduledBackupDir string` (مجلد الهدف — يمكن أن يكون مجلد Google Drive المحلي أو قرص خارجي أو مجلد مزامن)
    - `ScheduledBackupPassphrase string` (يُحجَب تلقائياً بـ `"REDACTED"` في `getRedactedConfig` ضمن `lib/api/support_bundle.go`!)
    - `ScheduledBackupRetention int` (`default:"7"`)
  - إنشاء `lib/backup/scheduler.go`:
    - خدمة خلفية متوافقة مع `suture.Service` (سياق `ctx` نظيف دون تسريب goroutines): تفحص الحالة المخزنة في `miscDB` (`syncds.backup.schedule.lastRun`), وعند حلول الموعد (يومي 24h أو أسبوعي 168h) تنفذ `ExportBundle` بصيغة `.stbackup` (عند وجود عبارة مرور) أو `.zip` وتكتبها ذرياً في `ScheduledBackupDir` باسم `sync-ds-auto-<shortID>-YYYYMMDD.stbackup`, ثم تحذف النسخ الزائدة عن `ScheduledBackupRetention`.
    - تسجل آخر حالة نجاح/فشل في الذاكرة و`miscDB` وتُطلق حدثاً في `evLogger` ليظهر في **مركز الإشعارات**.
  - إضافة نقاط API في `lib/api/api_backup.go`:
    - `GET /rest/system/backup/schedule` (حالة الجدولة وآخر نسخة ناجحة/خطأ).
    - `POST /rest/system/backup/schedule/run` (تشغيل النسخة المجدولة فوراً للاختبار).
- **الملفات المستهدفة (Go + GUI):**
  - `lib/backup/scheduler.go` *(جديد)*، `lib/backup/scheduler_test.go` *(جديد)*
  - `lib/config/optionsconfiguration.go`, `lib/config/config_test.go`
  - `lib/api/support_bundle.go` (حجب `ScheduledBackupPassphrase`), `lib/api/api_backup.go`, `lib/api/api.go`, `lib/api/api_backup_test.go`
  - `lib/syncthing/syncthing.go` (تسجيل خدمة `backup.Scheduler` في `suture` supervisor)
  - `gui/default/syncthing/settings/settingsModalView.html` (قسم **النسخ الاحتياطي المجدول إلى مجلد خارجي** في `#settings-backup`)
  - `gui/default/syncthing/core/syncthingController.js`, `lang-en.json`, `lang-ar.json`

#### 2.2 مركز التحديث داخل التطبيق (`In-App Update Center`)
- **التفاصيل المعمارية:**
  - توسيع بنية `Release` في `lib/upgrade/upgrade_common.go` بحقول GitHub Releases JSON: `Name string`, `Body string`, `PublishedAt string`.
  - تحديث `getSystemUpgrade` في `lib/api/api.go` ليُرجع مع التحديث: `releaseName`, `releaseNotes` (`rel.Body`), `releaseURL` (`rel.HTMLURL`), `publishedAt`, و`repoURL` (`build.RepoURL`).
  - تحديث `upgradeModalView.html` و`majorUpgradeModalView.html` لاستبدال روابط `syncthing/syncthing` بـ `upgradeInfo.releaseURL || 'https://github.com/amr603241/Sync-DS/releases'` وعرض ملخص `releaseNotes`.
  - إضافة بطاقة **"تحديثات Sync DS (In-App Update Center)"** في `aboutModalView.html` و`#settings-general` تعرض: الإصدار الحالي، أحدث إصدار على `amr603241/Sync-DS`، زر **"فحص التحديثات الآن"**، معاينة سجل التغييرات، وزر **"تحديث وإعادة تشغيل الآن"**.
- **الملفات المستهدفة:**
  - `lib/upgrade/upgrade_common.go`, `lib/upgrade/upgrade_test.go`
  - `lib/api/api.go`, `lib/api/api_upgrade_test.go` *(جديد)*
  - `gui/default/syncthing/core/upgradeModalView.html`, `majorUpgradeModalView.html`, `aboutModalView.html`
  - `gui/default/syncthing/settings/settingsModalView.html`, `syncthingController.js`, `lang-en.json`, `lang-ar.json`

- **التحقق للمرحلة 2:** `go vet ./...`, `go test ./lib/backup/... ./lib/upgrade/... ./lib/config/... ./lib/api/...`.

---

### المرحلة 3: قفل الجلسة بالرمز، مدير التعارضات، وإحصائيات المزامنة (المحور 3)

#### 3.1 قفل الواجهة برمز مرور سريع وحماية الجلسة (`Quick Lock / PIN & Session Guard`)
- **التفاصيل المعمارية:**
  - في `lib/config/guiconfiguration.go`: إضافة `QuickLockPINHash string` (`xml:"quickLockPinHash"`, مشفر بـ `bcrypt`) و`AutoLockMinutes int` (`xml:"autoLockMinutes"`). حجب `QuickLockPINHash` في `support_bundle.go` و`GET /rest/config/gui` (إرجاع مؤشر `quickLockEnabled` دون كشف الـ hash إلا داخلياً أو عند عدم تغييره).
  - إنشاء `lib/api/api_lock.go` وتعديل `lib/api/api_auth.go`:
    - حالة القفل محفوظة في الخادم (مرتبطة بمعرّف الجلسة أو حالة مثيل GUI في `miscDB` لتصمد أمام تحديث الصفحة `F5` ولا تُتجاوز من الواجهة فقط!).
    - نقاط النهاية:
      - `GET /rest/noauth/lock` (استعلام آمن لحالة القفل `{ locked, pinConfigured, autoLockMinutes }`)
      - `POST /rest/system/lock` (يقفل الواجهة فوراً)
      - `POST /rest/noauth/unlock` (يتحقق من رمز الـ PIN عبر `bcrypt.CompareHashAndPassword` مع `antiBruteForceSleep()` وحد محاولات فاشلة لمنع التخمين!)
      - `POST /rest/system/lock/pin` (تعيين/تغيير/إزالة PIN يتطلب أن تكون الجلسة غير مقفلة، والتحقق من الرمز الحالي إن وُجد).
    - في `api.go` / middleware: عند تفعيل حالة القفل، أي طلب REST محمي خارج `/rest/noauth/*` يُرجع `423 Locked` (`{"locked": true}`).
  - في الواجهة: زر قفل سريع في الشريط العلوي، عدّاد خمول (`mousemove`/`keydown`/`click`) يقفل الجلسة تلقائياً بعد `AutoLockMinutes`, وشاشة قفل أنيقة (`quickLockModalView.html` / غطاء كامل للشاشة) لإدخال رمز المرور السريع مع دعم `Enter` والرسائل العربية.
- **الملفات المستهدفة:**
  - `lib/config/guiconfiguration.go`, `lib/api/support_bundle.go`
  - `lib/api/api_lock.go` *(جديد)*, `lib/api/api_lock_test.go` *(جديد)*, `lib/api/api_auth.go`, `lib/api/api.go`
  - `gui/default/index.html`, `gui/default/syncthing/core/quickLockOverlayView.html` *(جديد)*, `settingsModalView.html` (`#settings-gui`), `syncthingController.js`, `overrides.css`, `lang-*.json`

#### 3.2 فاحص تعارضات الملفات وحلّها السريع (`Conflict Manager UI`)
- **التفاصيل المعمارية:**
  - إنشاء `lib/api/api_conflicts.go`:
    - `GET /rest/system/conflicts?folder=<optional>`: يمسح مجلدات التكوين بأمان عبر `folder.Filesystem()` باستخدام `Walk` محدود العمق والنتائج (مثلاً حد 500 تعارض + احترام `r.Context().Done()`) لاكتشاف كل ملف يطابق نمط تعارض Syncthing (`.sync-conflict-YYYYMMDD-HHMMSS-<devShort>.<ext>`).
    - يستخرج لكل تعارض: مسار الملف الأصلي المتوقع، وجود الأصل من عدمه، حجم وتاريخ تعديل كل من الأصل والتعارض، ومعرّف الجهاز المسبّب للتعارض.
    - `POST /rest/system/conflicts/resolve`: يتحقق أمنياً أن `folderID` موجود، وأن `conflictPath` مسار محلي (`fs.Rel` آمن بدون `..`) ويحمل `.sync-conflict-` فعلاً، ثم ينفّذ أحد إجراءين:
      - `delete_conflict`: حذف نسخة التعارض (`folderFS.Remove(conflictPath)`).
      - `keep_conflict`: استبدال الأصل بنسخة التعارض ذرياً عبر إعادة تسمية/نقل مع نسخ احتياطي آمن أو الحفاظ على الأصل القديم كملف مؤقت إذا فشل الاستبدال، ثم استدعاء `s.model.ScanFolders(...)` / `ScanFolderSubdirs` لتحديث الفهرس فوراً!
  - نافذة مخصصة (`conflictManagerModalView.html`): زر في بطاقة المجلد (أو قائمة الإجراءات ومركز الإشعارات) لعرض جميع التعارضات، مقارنة بصرية للحجم والتاريخ، وزرّي **حذف المكرر** و**اعتماد كأصل**.
- **الملفات المستهدفة:**
  - `lib/api/api_conflicts.go` *(جديد)*, `lib/api/api_conflicts_test.go` *(جديد)*, `lib/api/api.go`
  - `gui/default/syncthing/folder/conflictManagerModalView.html` *(جديد)*, `index.html`, `syncthingController.js`, `overrides.css`, `lang-*.json`

#### 3.3 إحصائيات وتقارير المزامنة (`Sync Analytics & Transfer History`)
- **التفاصيل المعمارية:**
  - إنشاء `lib/stats/transfer_history.go`:
    - مسجّل خفيف يستند إلى `miscDB` (`db.Typed` بمفتاح `syncds.analytics.daily.YYYY-MM-DD`) ويشترك في `ItemFinished` + `connectionsTotal` لتراكم حجم البيانات المرفوعة والمنزلة وعدد الملفات يومياً مع تفصيل لكل مجلد (وحد احتفاظ تلقائي 30 يوماً، دون تحميل الذاكرة).
  - إنشاء `lib/api/api_analytics.go`:
    - `GET /rest/system/analytics?days=14`: يُرجع السلسلة الزمنية اليومية، إجماليات (اليوم / 7 أيام / 30 يوماً)، وأكثر المجلدات نشاطاً بالبايت وعدد الملفات.
  - واجهة الرسوم البيانية (`analyticsModalView.html`):
    - رسم بياني تفاعلي خفيف باستخدام **SVG نقي** (أعمدة مزدوجة للرفع/التنزيل + تلميحات عند التمرير + متوافق 100% مع الثيمات الأربعة و`RTL`/`LTR`) دون الحاجة لإضافة مكتبات خارجية.
- **الملفات المستهدفة:**
  - `lib/stats/transfer_history.go` *(جديد)*, `lib/stats/transfer_history_test.go` *(جديد)*
  - `lib/api/api_analytics.go` *(جديد)*, `lib/api/api_analytics_test.go` *(جديد)*, `lib/api/api.go`, `lib/syncthing/syncthing.go`
  - `gui/default/syncthing/core/analyticsModalView.html` *(جديد)*, `index.html`, `syncthingController.js`, `overrides.css`, `lang-*.json`

- **التحقق للمرحلة 3:** `go vet ./...`, `go test ./lib/stats/... ./lib/config/... ./lib/api/...`.

---

### المرحلة 4: تحسينات خدمة Windows وأمر الفحص الشامل `doctor` (المحور 4)

#### 4.1 تحسين `sync-ds.exe service install` لحفظ المسار تلقائياً
- **التفاصيل المعمارية:**
  - إضافة علم `--home` اختياري على `serviceInstallCmd` في `cmd/syncthing/service.go` وتحديث `serviceDirArgs()` ليحفظ تلقائياً مسار `--home=<dir>` الفعلي عند التثبيت (بما في ذلك الكشف عن الوضع المحمول إذا وُجد `config.xml` بجانب `sync-ds.exe`، وحفظ `--home` بدقة حتى عند التشغيل بامتيازات Administrator).
  - تحديث كافة رسائل الخرج في `cmd/syncthing/service.go` لتعكس `"Sync DS Windows service"` بدلاً من `"Syncthing Windows service"`, وطباعة مسار الإعدادات المحفوظ في الخدمة عند التثبيت للشفافية الكاملة.
- **الملفات المستهدفة:**
  - `cmd/syncthing/service.go`
  - `cmd/syncthing/service_test.go` *(جديد)*

#### 4.2 إضافة أمر التشخيص الشامل `sync-ds.exe doctor`
- **التفاصيل المعمارية:**
  - إنشاء `cmd/syncthing/doctor.go` وتسجيله في `cmd/syncthing/main.go` (`Doctor doctorCmd` مع خيار `--json`):
    - ينفذ حزمة فحوصات غير تعديلية (Read-Only) ويعيد تقريراً منظماً (`[PASS]`, `[WARN]`, `[FAIL]`):
      1. **ملفات الهوية والتكوين:** سلامة `config.xml` وتطابق `cert.pem`/`key.pem` ومعرّف الجهاز.
      2. **المنافذ والشبكة:** التحقق من توفر أو استماع منفذ الواجهة (مثل `127.0.0.1:8384`) ومنافذ المزامنة (`22000 TCP/UDP`) والاكتشاف (`21027 UDP`).
      3. **جدار حماية Windows:** قراءة حالة قواعد جدار الحماية المرتبطة بـ `sync-ds.exe` أو المنفذ `22000` (عبر `netsh advfirewall firewall show rule name=all` على Windows دون أي تعديل على النظام).
      4. **حالة الخدمة والتشغيل التلقائي:** فحص `osutil.DefaultServiceManager("SyncDS").Status()` و`osutil.DefaultAutoStartManager("SyncDS").Status()`.
      5. **مساحة القرص والمجلدات:** التحقق من وجود مجلدات البيانات والمجلدات المشاركة ومساحة القرص الحرة المتوفرة عبر استدعاء نظام التشغيل (`GetDiskFreeSpaceExW` في `doctor_windows.go` و`syscall.Statfs` في `doctor_others.go`) مقارنةً بحد `minDiskFree`!
- **الملفات المستهدفة:**
  - `cmd/syncthing/doctor.go` *(جديد)*, `cmd/syncthing/doctor_windows.go` *(جديد)*, `cmd/syncthing/doctor_others.go` *(جديد)*, `cmd/syncthing/doctor_test.go` *(جديد)*
  - `cmd/syncthing/main.go`

- **التحقق للمرحلة 4:** `go vet ./...`, `go test ./cmd/syncthing/...`.

---

## التحقق الشامل وبناء الإصدار النهائي (`v2.1`)
بعد إتمام جميع المراحل الأربع:
1. فحص بنية JS (`node --check`) والتحقق الآلي من تطابق 100% لمفاتيح الترجمة بين `lang-en.json` و`lang-ar.json`.
2. تضمين الأصول المحدّثة:
   ```powershell
   go run build.go assets
   ```
3. الفحص الساكن والاختبارات الشاملة (بدون `-race` محلياً على Windows لعدم وجود `gcc`، ومع `-race` في CI):
   ```powershell
   go vet ./...
   go test -count=1 ./lib/build/... ./lib/upgrade/... ./lib/backup/... ./lib/stats/... ./lib/config/... ./lib/osutil/... ./lib/connections/... ./lib/discover/... ./lib/api/... ./cmd/syncthing/...
   ```
4. بناء النسخة النهائية وإجراء اختبارات CLI الحية:
   ```powershell
   go run build.go build sync-ds
   .\sync-ds.exe --version
   .\sync-ds.exe doctor
   .\sync-ds.exe service --help
   ```
