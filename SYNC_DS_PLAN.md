# خطة التحويل وإعادة التصميم الشاملة: **Sync DS — فضاء البيانات (Data Space)**

> **حالة المستند:** مسودة هندسية وتصميمية تفصيلية (قبل التنفيذ)  
> **المطوّر / العلامة التجارية:** عمرو الميدان — **فضاء البيانات (Data Space)**  
> **المنتج:** **Sync DS** (مبني على محرك Syncthing v2 مع توافقية بروتوكولية كاملة BEP / Discovery / Relays)  
> **المستودع المستهدف للتحديثات:** `<GITHUB_OWNER>/<GITHUB_REPO>` (مثال مقترح: `amralmaidan/sync-ds` — يُحدَّد الرابط النهائي قبل التنفيذ أو عبر متغير بناء `ldflags`)

---

## ملخص المعمارية الحالية المرصودة في المشروع
بعد فحص ملفات المستودع الحالية في مساحة العمل:
- **طبقة البناء والإصدار:** [build.go](file:///c:/Users/amr60/Videos/سينك/syncthing/build.go) (يضبط `targets["syncthing"]`، `binaryName: "syncthing"`، ويبني `versioninfo.json` ديناميكياً لأيقونة وبيانات Windows)، و[lib/build/build.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/build/build.go) (`Version`, `Codename`, `UserAgent()`).
- **طبقة التحديث الذاتي:** [lib/upgrade/upgrade_common.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/upgrade/upgrade_common.go) (`FetchLatestReleases`, `releaseNames`), [lib/upgrade/upgrade_supported.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/upgrade/upgrade_supported.go) (`archiveFileVisitor`, `verifyUpgrade`), [lib/upgrade/signingkey.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/upgrade/signingkey.go), و[lib/config/optionsconfiguration.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/config/optionsconfiguration.go) (`ReleasesURL`). *(ملاحظة: لا يوجد ملف `upgrade_github.go` في هذا الإصدار؛ منطق GitHub Releases JSON مدمج مباشرة في `upgrade_supported.go` و`upgrade_common.go`).*
- **طبقة البروتوكول والاستمرارية:** [lib/connections/service.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/connections/service.go) (`ClientName`), [lib/osutil/service.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/osutil/service.go) و[service_windows.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/osutil/service_windows.go) و[autostart_windows.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/osutil/autostart_windows.go).
- **طبقة النسخ الاحتياطي وREST API:** [lib/backup/backup.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/backup/backup.go), [lib/backup/crypto.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/backup/crypto.go), [lib/api/api_backup.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/api/api_backup.go), [lib/api/api.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/api/api.go).
- **طبقة الواجهة (AngularJS 1.x + Bootstrap 3 دون Node.js):** [index.html](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/index.html), [tokens.css](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/assets/css/tokens.css), [overrides.css](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/assets/css/overrides.css), [aboutModalView.html](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/syncthing/core/aboutModalView.html), وملفات الثيمات الأربعة (`default`, `light`, `dark`, `black`).

---

## المحور الأول: تغيير الهوية والعلامة التجارية إلى منتجك الخاص (**Sync DS — فضاء البيانات**)

### 1.1 توحيد الاسم والبيانات الوصفية (Identity & Executables)
- **الاسم الرسمي:** `Sync DS` (العنوان العربي المصاحب: **فضاء البيانات — Data Space**).
- **أسماء بديلة مقترحة (للاختيار إذا رغبت):** `Sync DS` (موصى به: تقني قصير وواضح)، أو `DataSpace Sync (DS)`، أو `SyncDS Core`.
- **الملف التنفيذي وأهداف البناء:**
  - تحديث [build.go](file:///c:/Users/amr60/Videos/سينك/syncthing/build.go):
    - إضافة/تحديث target باسم `sync-ds` (مع إبقاء `syncthing` كاسم مستعار للتوافق إن استُدعي في سكربتات قديمة أو تحويله إلى `binaryName: "sync-ds"` بحيث ينتج `sync-ds.exe` على Windows و`sync-ds` على Linux/macOS).
    - تحديث حقول `shouldBuildSyso` التي تولّد `versioninfo.json` لملف `resource.syso`:
      - `CompanyName`: `"عمرو الميدان / فضاء البيانات — Data Space"`
      - `FileDescription`: `"Sync DS - منصة مزامنة الملفات الذكية والمباشرة"`
      - `InternalName`: `"sync-ds"`
      - `OriginalFilename`: `"sync-ds.exe"`
      - `ProductName`: `"Sync DS"`
      - `LegalCopyright`: `"Copyright © 2026 Amr Al-Maidan (Data Space) & Contributors (MPL-2.0)"`
      - `IconPath`: `"assets/sync-ds-logo.ico"` (توليد أيقونة `.ico` جديدة من الشعار الهندسي لـ **Sync DS**).
  - تحديث [lib/build/build.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/build/build.go):
    - دعم متغيرات قابلة للحقن عبر `-ldflags -X`: `ProductName = "Sync DS"`, `RepoURL`, `ReleasesURL`, و`UserAgent()` ليُرجع `sync-ds (<version>)`.

### 1.2 توحيد اسم خدمة Windows والتشغيل التلقائي
- **[lib/osutil/service.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/osutil/service.go):**
  - `DefaultServiceName = "SyncDS"`
  - `DefaultServiceDisplayName = "Sync DS Background Service"`
  - `DefaultServiceDescription = "خدمة المزامنة المستمرة لفضاء البيانات (Sync DS) — مزامنة آمنة ولا مركزية."`
- **[lib/osutil/autostart_windows.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/osutil/autostart_windows.go) و[lib/api/api.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/api/api.go) و[lib/api/api_persistence.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/api/api_persistence.go):**
  - تغيير قيمة مفتاح التسجيل في `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` إلى `"SyncDS"` (مع تنظيف تلقائي اختياري لأي مفتاح قديم باسم `"Syncthing"` عند التفعيل حتى لا يتضارب التشغيل المزدوج).

### 1.3 الهوية البصرية والشعارات وصفحة About
- **شعارات متجهية مخصصة (`SVG`) وFavicon حالات التشغيل:**
  - إنشاء شعارات جديدة تحت `gui/default/assets/img/`:
    - `sync-ds-logo-horizontal.svg` (رمز هندسي يجمع حرفي `DS` وعقدتي مزامنة مترابطتين بنبض سماوي/أزرق).
    - `sync-ds-logo-mark.svg` و`safari-pinned-tab.svg`.
    - `favicon-default.png`, `favicon-sync.png`, `favicon-pause.png`, `favicon-notify.png` (بتصميم موحد يحمل شارة `DS`).
- **[gui/default/index.html](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/index.html):**
  - تحديث `<title ng-bind="thisDeviceName() + ' | Sync DS'"></title>`.
  - تحديث شريط العلامة التجارية (`.navbar-brand`) ليظهر شعار `Sync DS` مع وسم فرعي اختياري **فضاء البيانات** في الشاشات الكبيرة.
  - استبدال الروابط الخارجية في قائمة Help بروابط مستودعك الخاص (Releases / Issues / Documentation / Source Code) مع إبقاء المرجعية للترخيص `MPL v2.0`.
- **[gui/default/syncthing/core/aboutModalView.html](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/syncthing/core/aboutModalView.html):**
  - عرض شعار **Sync DS — فضاء البيانات**، اسم المطور (**عمرو الميدان / فضاء البيانات — Data Space**)، رابط مستودع GitHub الخاص بك، رقم الإصدار وتفاصيل البناء، وتوضيح الاعتماد على محرك Syncthing مفتوح المصدر بموجب ترخيص `MPL v2.0` مع حفظ حقوق المساهمين.

### 1.4 التوافق البروتوكولي الكامل (Protocol Compatibility Guarantee)
- **عدم كسر البروتوكول:** الإبقاء التام على رسائل `proto/bep/*.proto` وأرقام الحقول ومنافذ الاكتشاف المحلي (`21027/udp`) والترحيل (`dynamic+https://relays.syncthing.net/endpoint`) ومعرفات الأجهزة (`DeviceID` بصيغة Base32 + Luhn check digits).
- **تعديل ذكي لـ BEP `ClientName`:**
  - في [lib/connections/service.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/connections/service.go) (`Hello.ClientName`): ضبط القيمة إلى `"sync-ds"` (متوافق 100% مع قيد `max_len = 1024` في `proto/bep/bep.proto`).
  - في [cmd/syncthing/main.go](file:///c:/Users/amr60/Videos/سينك/syncthing/cmd/syncthing/main.go) دالة `autoUpgrade`: تغيير الشرط `data["clientName"] != "syncthing"` إلى `data["clientName"] != "sync-ds"` حتى لا تحاول نسخة Sync DS الترقية أو المقارنة تلقائياً عند الاتصال بجهاز Syncthing قياسي آخر، بينما تبقى المزامنة ثنائية الاتجاه مع Syncthing القياسي تعمل بسلاسة تامة.

---

## المحور الثاني: ربط التحديثات التلقائية بمستودعك الخاص على GitHub

### 2.1 مصدر التحديثات القابل للضبط (`ReleasesURL` + `ldflags`)
- **تعديل القيمة الافتراضية في Go:**
  - إضافة متغيرات قابلة للحقن وقت البناء في [lib/build/build.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/build/build.go):
    - `DefaultReleasesURL = "https://api.github.com/repos/<GITHUB_OWNER>/<GITHUB_REPO>/releases"`
    - `DefaultRepoURL = "https://github.com/<GITHUB_OWNER>/<GITHUB_REPO>"`
  - تحديث [lib/config/optionsconfiguration.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/config/optionsconfiguration.go) و[lib/config/config.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/config/config.go) لاستخدام `build.DefaultReleasesURL` كقيمة افتراضية عند إنشاء إعدادات جديدة (وتحديث الإعدادات القديمة تلقائياً إذا كانت لا تزال تشير إلى `upgrades.syncthing.net` عند تشغيل Sync DS ما لم يُخصَّص عنوان آخر يدوياً).
  - دعم متغير البيئة `SYNCDS_RELEASES_URL` / `SYNCDS_REPO_URL` في [build.go](file:///c:/Users/amr60/Videos/سينك/syncthing/build.go) لتمريرهما تلقائياً عبر `-ldflags`.

### 2.2 مطابقة الأصول والتحقق الأمني في `lib/upgrade/`
- **[lib/upgrade/upgrade_common.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/upgrade/upgrade_common.go):**
  - تحديث `releaseNames(tag string)` لتتطابق مع صيغة إصدارات منتجك:
    - `sync-ds-windows-amd64-<tag>.zip`
    - `sync-ds-linux-amd64-<tag>.tar.gz`
    - `sync-ds-darwin-arm64-<tag>.tar.gz` (إلخ عبر `fmt.Sprintf("sync-ds-%s-%s-%s.", ...)`)
- **[lib/upgrade/upgrade_supported.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/upgrade/upgrade_supported.go) و[lib/upgrade/signingkey.pem](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/upgrade/signingkey.pem):**
  - تحديث `archiveFileVisitor` ليبحث عن الملف التنفيذي `"sync-ds"` و`"sync-ds.exe"` (مع الاحتفاظ بدعم احتياطي لـ `"syncthing.exe"` عند الضرورة أثناء الانتقال)، وتحديث `writeBinary` لاستخدام بادئة `"sync-ds"`.
  - **التحقق المزدوج (ECDSA Signature + SHA256SUMS):**
    - توليد زوج مفاتيح توقيع خاص بك (ECDSA P-256/P-521 المتوافق مع `lib/signature`) وتضمين المفتاح العام الجديد في [signingkey.pem](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/upgrade/signingkey.pem) وتخزين المفتاح الخاص في GitHub Actions Secret (`SYNC_DS_SIGNING_KEY`).
    - بالإضافة إلى ذلك، دعم تنزيل ملف `SHA256SUMS` من نفس إصدار GitHub Release (عند توقيعه أو كتحقق إضافي من بصمة الأرشيف قبل فكه `verifyAssetSHA256`) لضمان عدم تثبيت أي حزمة تالفة أو معدّلة.
    - تحديث `upgradeClientGet` ليضيف `Accept: application/vnd.github+json` لطلبات فحص `releases` JSON، و`Accept: application/octet-stream` عند تنزيل الأصل (`asset.URL`) كما يطلب GitHub API.
- **تغطية الاختبارات (`lib/upgrade/upgrade_test.go`):**
  - إضافة اختبارات جدولية (table-driven tests) لمطابقة أسماء `sync-ds-<os>-<arch>-vX.Y.Z.zip`، والتحقق من بصمة `SHA256SUMS` والتوقيع عبر خادم `httptest.Server` يحاكي GitHub Releases API.

### 2.3 أتمتة الإصدار عبر GitHub Actions (`.github/workflows/release.yml`)
- إنشاء مسار عمل نظيف [.github/workflows/release.yml](file:///c:/Users/amr60/Videos/سينك/syncthing/.github/workflows/release.yml) يعمل تلقائياً عند دفع Tag يبدأ بـ `v*` (أو تشغيل يدوي `workflow_dispatch`):
  1. بناء الأصول المدمجة (`go run build.go assets`).
  2. تشغيل الاختبارات (`go vet ./...` و`go test ./...`).
  3. البناء لمصفوفة المنصات (`windows/amd64`, `windows/arm64`, `linux/amd64`, `linux/arm64`, `darwin/arm64`) وتوليد `sync-ds-<os>-<arch>-<tag>.zip` / `.tar.gz`.
  4. توقيع كل ملف تنفيذي بملف `release.sig` المدمج داخل الأرشيف (إذا كان سر `SYNC_DS_SIGNING_KEY` مضبوطاً) وتوليد ملف `SHA256SUMS` شامل لجميع الحزم.
  5. نشر GitHub Release تلقائياً عبر `softprops/action-gh-release` ورفع جميع ملفات `.zip` و`.tar.gz` و`SHA256SUMS`.

---

## المحور الثالث: إعادة تصميم الواجهة بالكامل بجمالية وترتيب فائق

> **المبدأ التصميمي (حسب `frontend-design` و`ui-ux-pro-max` و`web-design-guidelines`):**  
> لوحة تحكم تقنية دقيقة (*Technical Control Plane*) بهوية **فضاء البيانات**: مساحات تنفس واضحة، تدرج بصري يبرز المعلومة المهمة أولاً (صحة المزامنة ونقل البيانات)، خط عربي هندسي مقروء ومريح، مع الحفاظ 100% على `AngularJS 1.x` و`Bootstrap 3` و`Fancytree` دون الحاجة إلى `Node.js` في البناء.

### 3.1 شريط علوي أنيق وإعادة هيكلة التخطيط (`Layout Overhaul`)
- **[gui/default/index.html](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/index.html):**
  - **Top Command Bar:** شريط علوي بارتفاع متوازن (`60px`) يحتوي على:
    1. شعار **Sync DS** + اسم الجهاز المحلي + شارة وضع التشغيل (`خدمة خلفية` / `مراقب دائم` / `جلسة عادية`).
    2. **مبدّل وضع السرعة السريع (Bandwidth Profile Pill)** مباشرة في الشريط العلوي (`أقصى سرعة` / `متوازن` / `توفير بيانات`).
    3. زر **سجل النشاط الأخير (Activity Feed)** بشارة عداد للتغييرات الحديثة.
    4. مبدّل الثيم السريع (`Auto` / `Light` / `Dark` / `Black OLED`) + مبدّل اللغة + قائمة المساعدة والإجراءات.
  - **لوحة الملخص الذكية (Telemetry Strip):** 4 بطاقات موحدة الارتفاع (الحالة العامة، سرعة الرفع/التنزيل الحية، الأجهزة المتصلة/الإجمالي، المجلدات السليمة/المحتاجة انتباه) مع مؤشرات بصرية (`svg` + ألوان دلالية لا تعتمد على اللون وحده).
  - **شبكة العمل الرئيسية (Balanced 2-Column Dashboard):**
    - عمود المجلدات (`col-lg-7` / `col-md-6`) وعمود الأجهزة (`col-lg-5` / `col-md-6`) أو تقسيم متجاوب مريح، مع شريط بحث وفلاتر سريعة لكل عمود (`الكل`، `قيد المزامنة`، `متوقف`، `تنبيه`) وأزرار إجراءات موحدة الموضع.

### 3.2 إتقان الثيمات الأربعة (`Auto`, `Light`, `Dark`, `Black OLED`) ودعم `RTL`
- **[gui/default/assets/css/tokens.css](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/assets/css/tokens.css) + [overrides.css](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/assets/css/overrides.css):**
  - تحديث لوحة الألوان الجوهرية لهوية **Sync DS**:
    - Accent Primary: `#1D4ED8` / `#2563EB` (أزرق بيانات عميق واضح التباين ≥ 4.5:1)
    - Secondary Pulse: `#0891B2` (سماوي للمزامنة الجارية)
    - Semantic States: Emerald `#059669` (متزامن)، Amber `#D97706` (تحذير/تقييد)، Rose `#DC2626` (خطأ).
  - إضافة ثيم **Auto** ذكي في `lib/api/` / `gui/` يتبع تفضيل النظام `@media (prefers-color-scheme: dark)` عند اختيار `auto`، مع صقل الثيمات الثلاثة الثابتة:
    - [gui/light/assets/css/theme.css](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/light/assets/css/theme.css)
    - [gui/dark/assets/css/theme.css](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/dark/assets/css/theme.css)
    - [gui/black/assets/css/theme.css](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/black/assets/css/theme.css) (تباين نقي لشاشات OLED على `#000000` وبطاقات `#0A0D12`).
  - **الخطوط العربية والتقنية (Offline-First Font Stack):**
    - تضمين خط عربي/لاتيني خفيف محلياً أو ضبط مكدس خطوط حديث عالي الوضوح (`"IBM Plex Sans Arabic", "Cairo", "Segoe UI", "Tahoma", sans-serif`) مع خط أحادي المسافة (`"JetBrains Mono", "Cascadia Mono", Consolas, monospace`) للقيم التقنية المعزولة عبر `.st-ltr-value` (`direction: ltr; unicode-bidi: isolate;`).
  - **سلامة `RTL` و`Fancytree` والجوال:**
    - استخدام الخصائص المنطقية (`margin-inline`, `padding-inline`, `text-align: start`)، وضمان عمل `Fancytree` داخل نافذة اختيار المسار وتعديل التجاهلات دون انعكاس أيقونات الشجرة، وأهداف لمس لا تقل عن `44×44px` على الشاشات الصغيرة.

---

## المحور الرابع: تبسيط ربط الأجهزة ونسخها الاحتياطي للاستعادة الفورية

### 4.1 رمز الدعوة السريع / رابط الاقتران (`1-Click Invite Token`)
- **تنسيق رمز الدعوة (`STINV1-...`):**
  - نص قصير من سطر واحد مشفر بصيغة Base64URL لـ JSON مضغوط يحتوي فقط على بيانات الاتصال العامة الآمنة:
    - `v`: `1` (رقم النسخة)
    - `id`: `DeviceID`
    - `n`: `اسم الجهاز`
    - `a`: `أهم عناوين الاتصال` (LAN + WAN + `dynamic`)
    - `t`: `طابع وقت الإنشاء`
    - `c`: `رمز ترحيب/تحقق اختياري (4 حروف)`
  - لا يحتوي الرمز على أي مفاتيح خاصة أو أسرار مجلدات، ويُلصَق في خطوة واحدة فقط.
- **نقطة API ودعم الواجهة:**
  - تحديث [lib/api/api_backup.go](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/api/api_backup.go) (`GET /rest/system/profile` يولّد أيضاً حقل `inviteToken` مع دعم `POST /rest/system/invite/parse` للتحقق الفوري في الخلفية).
  - في [idqrModalView.html](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/syncthing/device/idqrModalView.html):
    - بطاقة **"رمز الدعوة السريع"** بجانب الـ QR Code مع زر **"نسخ رمز الدعوة"** وزر **"مشاركة سريعة"** (يستفيد من Web Share API على الأجهزة الداعمة مع بديل النسخ/البريد/SMS).
  - في [editDeviceModalView.html](file:///c:/Users/amr60/Videos/سينك/syncthing/gui/default/syncthing/device/editDeviceModalView.html):
    - حقل **"لصق رمز الدعوة أو معرّف الجهاز"** يكتشف تلقائياً إن كان النص `STINV1-...` ويفكّه فورياً ليملأ `Device ID` والاسم والعناوين ويشغّل التحقق اللحظي بضغطة واحدة (أو يحفظ فوراً بزر **ربط وموافقة تلقائية**).

### 4.2 تطوير النسخ الاحتياطي لقائمة الأجهزة والهوية (`Device Fleet & Identity Backup`)
بناءً على حزمة [lib/backup/](file:///c:/Users/amr60/Videos/سينك/syncthing/lib/backup/backup.go) القائمة حالياً، سيتم توسيعها بوضوح إلى **وضعين متكاملين** في الواجهة والـ CLI والـ API:

1. **الوضع الأول — النسخ الكامل للهوية والأجهزة والمجلدات (`.stbackup` مشفر / `.zip`):**
   - يحتفظ بـ `cert.pem` و`key.pem` و`config.xml` (بما فيها كل الأجهزة المقترنة والمجلدات وإعداداتها) لاستعادة نفس `Device ID` وكل الأجهزة بعد الفورمات فوراً.
   - تحسين نافذة الإعدادات (`#settings-backup`) لعرض ملخص مرئي قبل الاستعادة: عدد الأجهزة المقترنة وعدد المجلدات الموجودة داخل الحزمة.

2. **الوضع الثاني — تصدير واستيراد أسطول الأجهزة المقترنة فقط (`Device Roster JSON` — `.syncds-devices.json`):**
   - **الفائدة:** عند تثبيت **Sync DS** على جهاز *جديد* بهوية `Device ID` جديدة دون الرغبة في استبدال هويته، يمكن استيراد كل الأجهزة المقترنة من جهازك القديم دفعة واحدة (مع أسمائها، عناوينها، إعدادات الضغط، وحالة Introducer/AutoAccept) دون المساس بـ `cert.pem` أو `key.pem`.
   - **الملفات المستهدفة:**
     - `lib/backup/roster.go` + `lib/backup/roster_test.go`:
       - `ExportDeviceRoster(cfg config.Configuration) ([]byte, DeviceRoster, error)` (يستثني الجهاز المحلي ويزيل أي أسرار غير مطلوبة مثل كلمات مرور التشفير الحساسة أو يجعلها اختيارية بوضوح).
       - `ImportDeviceRoster(data []byte, cfgWrapper config.Wrapper, mode string)` بوضعين: `merge` (دمج وإضافة الأجهزة غير الموجودة دون حذف الحالي) أو `update` (إضافة + تحديث الأسماء والعناوين للأجهزة الموجودة)، مع حفظ لقطة أمان محلية قبل التطبيق!
     - `lib/api/api_backup.go`:
       - `GET /rest/system/backup/devices` (تصدير قائمة الأجهزة JSON).
       - `POST /rest/system/backup/devices/import` (مع `dryRun` للمعاينة ثم التطبيق الذري عبر `cfg.Modify`).
     - `cmd/syncthing/backup.go`:
       - `sync-ds backup export-devices --out=...`
       - `sync-ds backup import-devices --in=... [--merge|--update] [--dry-run]`
     - `gui/default/syncthing/settings/settingsModalView.html` (`#settings-backup`):
       - قسم مستقل وواضح تحت عنوان **"نسخ واستعادة الأجهزة المقترنة فقط (Roster)"** بزرّي تصدير واستيراد مع معاينة أسماء الأجهزة قبل الدمج.

---

## المحور الخامس: ميزات إضافية ذكية لرفع قيمة **Sync DS**

### 5.1 مراقب صحة الاتصال والتشخيص السريع (`Connection Health & Diagnostics`)
- **الخلفية (`lib/api/api_diagnostics.go` و`lib/api/api.go`):**
  - نقطة `GET /rest/system/diagnostics/devices` (أو `?device=<id>`): تفحص حالة كل جهاز مقترن من `s.connectionsService.ConnectionStatus()` و`s.model.ConnectionStats()` و`s.discoverer.Lookup()` وتُرجع تشخيصاً منظماً:
    - نوع الاتصال الحالي: `direct-lan` (مباشر على الشبكة المحلية)، `direct-wan` (مباشر عبر الإنترنت)، `relay` (عبر خادم ترحيل)، أو `disconnected` (غير متصل).
    - زمن الاستجابة / آخر نشاط، العنوان النشط الفعلي، والسبب التشخيصي المفسَّر بوضوح (مثل: الجهاز متوقف مؤقتاً، لا توجد عناوين في Discovery، تعذر الوصول للمنفذ — حظر جدار حماية محتمل، الترحيل معطل، أو عدم توافق الشهادة).
- **الواجهة:**
  - شارة نوع الاتصال داخل بطاقة كل جهاز (`مباشر LAN` / `مباشر WAN` / `عبر Relay`) + زر **"فحص الاتصال"** يفتح بطاقة تشخيص سريعة بعبارات عربية واضحة واقتراح حل مباشر لكل حالة.

### 5.2 أوضاع السرعة وجدولة المزامنة الذكية (`Bandwidth Profiles & Smart Schedule`)
- **الخلفية (`lib/config/optionsconfiguration.go` و`lib/api/api_profiles.go`):**
  - إضافة ملفات سرعة معيارية تُطبّق فورياً على `MaxSendKbps` / `MaxRecvKbps` / `LimitBandwidthInLan` (أو تُحفظ في إعداد بسيط `BandwidthProfile`: `unlimited` / `balanced` / `eco`):
    - **أقصى سرعة (`unlimited`):** بلا قيود.
    - **متوازن (`balanced`):** تقييد ذكي (مثلاً `4096 KB/s` تنزيل / `2048 KB/s` رفع — قابل للتخصيص).
    - **توفير البيانات/الطاقة (`eco`):** حد منخفض (`512 KB/s` — مناسب للباقات المحدودة أو البطارية).
  - **جدولة ذكية اختيارية (`QuietHoursEnabled`):** إمكانية تحديد فترة هدوء (ساعة البداية/النهاية) ينتقل فيها النظام تلقائياً إلى وضع التوفير أو الإيقاف المؤقت ثم يعود لأقصى سرعة تلقائياً عبر خدمة خفيفة في Go.
- **الواجهة:**
  - مبدّل سريع في الشريط العلوي (`index.html`) + قسم مختصر في تبويب الإعدادات العام/الاتصالات.

### 5.3 سجل النشاط المبسط والمفهوم (`Human-Readable Activity Feed`)
- **الخلفية (`lib/api/api_activity.go` و`lib/api/api.go`):**
  - تجميع وتنسيق آخر الأحداث من حلقة الأحداث (`ItemFinished`, `FolderCompletion`, `DeviceConnected`, `DeviceDisconnected`, `ConfigSaved`, `LocalIndexUpdated`) في نقطة `GET /rest/system/activity?limit=50` بصيغة مفهومة للبشر (الوقت، نوع الحدث، اسم المجلد/الجهاز الودي بدلاً من ID الخام، المسار النسبي للملف، الإجراء: أُضيف/عُدّل/حُذف/اتصل، والحالة).
- **الواجهة (`gui/default/syncthing/core/activityDrawerModalView.html` أو لوحة جانبية منبثقة):**
  - لوحة **"النشاط الأخير"** مرتبة زمنياً بأيقونات واضحة وألوان هادئة (إنشاء، تحديث، حذف، اتصال جهاز) مع فلتر حسب المجلد أو نوع النشاط.

---

## ملخص خريطة الملفات المستهدفة

| المحور | ملفات Go الخلفية وCI | ملفات الواجهة (HTML / CSS / JS / Lang / Assets) |
| :--- | :--- | :--- |
| **1. العلامة التجارية `Sync DS`** | `build.go`, `lib/build/build.go`, `lib/osutil/service.go`, `lib/osutil/autostart_windows.go`, `lib/connections/service.go`, `lib/api/api.go`, `lib/api/api_persistence.go`, `cmd/syncthing/main.go` | `gui/default/index.html`, `gui/default/syncthing/core/aboutModalView.html`, `gui/default/assets/img/sync-ds-*.svg`, `favicon-*.png`, `assets/logo.ico` |
| **2. التحديث الذاتي وCI** | `lib/upgrade/upgrade_common.go`, `lib/upgrade/upgrade_supported.go`, `lib/upgrade/signingkey.pem`, `lib/upgrade/upgrade_test.go`, `lib/config/optionsconfiguration.go`, `.github/workflows/release.yml` | `gui/default/syncthing/core/upgradeModalView.html` (أو نصوص الترقية في `lang-*.json`) |
| **3. إعادة تصميم الواجهة** | *(لا تغيير خلفي — يتم تضمينه عبر `go run build.go assets`)* | `gui/default/index.html`, `gui/default/assets/css/tokens.css`, `overrides.css`, `gui/{light,dark,black}/assets/css/theme.css`, `gui/default/syncthing/core/localeService.js`, `lang-en.json`, `lang-ar.json` |
| **4. الاقتران والنسخ الاحتياطي** | `lib/backup/roster.go`, `lib/backup/roster_test.go`, `lib/backup/backup.go`, `lib/api/api_backup.go`, `lib/api/api_backup_test.go`, `cmd/syncthing/backup.go`, `cmd/syncthing/backup_test.go` | `gui/default/syncthing/device/idqrModalView.html`, `editDeviceModalView.html`, `gui/default/syncthing/settings/settingsModalView.html`, `syncthingController.js` |
| **5. الميزات الذكية** | `lib/api/api_diagnostics.go`, `lib/api/api_profiles.go`, `lib/api/api_activity.go`, `lib/config/optionsconfiguration.go`, وملفات اختبارات `*_test.go` | `gui/default/index.html`, `gui/default/syncthing/core/activityModalView.html`, `deviceDiagnosticsModalView.html`, `syncthingController.js` |

---

## آلية البناء والاختبار المعتمدة (`go run build.go`)

عند البدء بالتنفيذ، سيتم التحقق في نهاية كل مرحلة وعند الإغلاق النهائي عبر الخطوات التالية:
1. **فحص الواجهة والترجمة:**
   - `node --check` على جميع ملفات JS المعدّلة، والتحقق الآلي من تطابق المفاتيح 100% بين `lang-en.json` و`lang-ar.json`.
2. **توليد الأصول المدمجة:**
   ```powershell
   go run build.go assets
   ```
3. **الفحص الساكن والاختبارات:**
   ```powershell
   go vet ./...
   go test ./lib/build/... ./lib/upgrade/... ./lib/backup/... ./lib/config/... ./lib/osutil/... ./lib/api/... ./cmd/syncthing/...
   ```
   *(ملاحظة البيئة: على Windows بدون `gcc`/`cgo` تُشغَّل الاختبارات بدون `-race`، بينما يُشغَّل `go test -race ./...` على بيئة Linux في GitHub Actions CI).*
4. **بناء الملف التنفيذي النهائي `sync-ds.exe` وفحصه:**
   ```powershell
   go run build.go -target sync-ds build
   .\sync-ds.exe --version
   .\sync-ds.exe backup --help
   ```
   *(أو `go run build.go build` بعد ضبط `sync-ds` كـ target افتراضي مع تمرير رابط مستودعك عبر متغيرات البناء).*

---

## نقاط نحتاج تأكيدك عليها قبل بدء التنفيذ
1. **رابط مستودع GitHub الفعلي** الذي تريد ربط التحديثات التلقائية وGitHub Releases به (مثلاً: `https://github.com/amralmaidan/sync-ds`).
2. **الاسم النهائي المفضل:** هل نعتمد **`Sync DS`** بالضبط مع الملف التنفيذي `sync-ds.exe` واسم خدمة Windows `SyncDS`؟
3. **آلية توقيع التحديثات:** هل تفضّل إنشاء زوج مفاتيح توقيع جديد خاص بك (`signingkey.pem` العام في الكود + المفتاح الخاص في GitHub Secret) مع `SHA256SUMS`، أم الاكتفاء بالتحقق عبر `SHA256SUMS` لسهولة البناء الأولي؟
