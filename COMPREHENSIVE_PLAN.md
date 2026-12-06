# الخطة الهندسية والتصميمية الشاملة (Master Evolution Plan) — Syncthing

تضع هذه الوثيقة خطة تطوير متكاملة لرفع جودة مشروع **Syncthing** عبر أربعة محاور استراتيجية، استناداً إلى الفحص المباشر لبنية المشروع الحالية (بما في ذلك التحديثات الأخيرة في `tokens.css` و`overrides.css` و`api_persistence.go` و`monitor.go`)، ووفق إرشادات المهارات المثبتة والمفعّلة:
- **مهارات التصميم والواجهة:** `frontend-design`، `web-design-guidelines`، `ui-ux-pro-max`.
- **مهارات Go والأمان وواجهات الأوامر:** `golang-pro`، `golang-security`، `golang-cli`، `protobuf`.

> **ملاحظة أمنية حول اختيار المهارات:** أثناء الفحص تم تثبيت `vercel-labs/agent-skills@web-design-guidelines` و`nextlevelbuilder/ui-ux-pro-max-skill@ui-ux-pro-max` و`samber/cc-skills-golang@golang-security` و`samber/cc-skills-golang@golang-cli` ونسخها إلى `~/.gemini/antigravity/skills/`. أما مهارة `pbakaus/impeccable` فقد تم استبعادها وإزالتها لظهور تنبيه أمني حرج (`Snyk: FAIL · CRITICAL`) واعتمادها على تنزيل ملف تنفيذي خارجي.

---

## الحالة الراهنة المستخلصة من فحص المشروع

1. **الواجهة (`gui/`):**
   - تعتمد على `AngularJS 1.x` و`Bootstrap 3` مع `tokens.css` و`overrides.css` والثيمات الأربعة (`default`، `light`، `dark`، `black`).
   - لا تزال لوحة التحكم الرئيسية تفتقر إلى شريط ملخص علوي فوري (Telemetry Summary Strip) يجمع معدلات النقل وحالة التزامن والأجهزة النشطة والتخزين في نظرة واحدة، كما أن النوافذ المنبثقة (`editFolderModalView.html`، `editDeviceModalView.html`، `settingsModalView.html`، `neededFilesModalView.html`، `restoreVersionsModalView.html`، `aboutModalView.html`) لا تتبع بعد إيقاعاً بصرياً موحداً أو قواعد `web-design-guidelines` الكاملة (`aria-label` للأزرار الأيقونية، `aria-live="polite"`، أهداف لمس `44px` على الجوال).
2. **التعريب والاتجاه (`lang-ar.json` وRTL):**
   - يحتوي `lang-en.json` على `562` مفتاحاً، بينما يحتوي `lang-ar.json` على `560` مفتاحاً (بنقص 3 مفاتيح قائمة، أبرزها حدود الحجم في Versioning ومفتاح `theme`).
   - عند فحص `61` ملف HTML/JS داخل `gui/default/` تم رصد `33` سلسلة نصية غير مغطاة في `lang-ar.json` و`lang-en.json` (تضم نصوص الميزات الجديدة `Background & Startup` / `Always-On` / `Windows Service`، وبعض النصوص ذات الكيانات مثل `Send &amp; Receive`).
   - توجد فروق في صيغة المتغيرات داخل `lang-ar.json` (`{{foldertype}}` / `{{name}}` مقابل `{%foldertype%}` / `{%name%}`) وتحتاج مراجعة وتوحيداً في العرض، كما تحتاج أيقونات الاتجاه و`Fancytree` والحاويات المنسدلة إلى ضبط RTL أدق، مع تحسين الخط العربي وتباعد الأسطر.
3. **إضافة الأجهزة والاكتشاف (`editDeviceModalView.html` و`validDeviceidDirective.js`):**
   - تُعرض الأجهزة القريبة حالياً كقائمة نصية بسيطة غير منسقة (`discoveryUnknown.slice(0, 5)`) تعرض المعرّف الخام (56 حرفاً) فقط بدون اسم الجهاز أو عناوينه أو زر إقران مباشر.
   - النقر على المعرّف يغيّر النموذج `currentDevice.deviceID = id` مباشرة دون تشغيل `$parsers` في `validDeviceidDirective.js`، كما أن حقل الإدخال يرسل طلب HTTP عند كل ضغطة مفتاح بدون debounce، وتوزيع المجلدات المشتركة مخفي في تبويب ثانٍ (`#device-sharing`) بدلاً من دمجه في خطوة إقران سريعة.
4. **الهوية والنسخ الاحتياطي (`lib/locations/locations.go` و`lib/config/` و`lib/api/support_bundle.go`):**
   - هوية Syncthing الفعلية (Device ID) مشتقة من `cert.pem` و`key.pem` إلى جانب `config.xml` (و`https-cert.pem` / `https-key.pem`) في `ConfigBaseDir`، بينما يوفر `support_bundle.go` حالياً حزمة تشخيصية للقراءة فقط تُخفي الأسرار (`REDACTED`) ولا تحفظ الهوية أو تتيح الاستعادة.

---

## المحور الأول: إعادة تصميم شاملة ومتكاملة للواجهة (Complete Web GUI Redesign & UX Overhaul)

تُبنى هذه المرحلة على `tokens.css` والثيمات الأربعة مع الالتزام الكامل بـ **AngularJS 1.x** و**Bootstrap 3** و`go run build.go assets` دون إضافة Node.js.

### المرحلة 1.1: شريط الملخص الفوري والتسلسل البصري (Telemetry Summary Strip & Visual Hierarchy)
- **الملفات المستهدفة:**
  - `gui/default/index.html`
  - `gui/default/assets/css/tokens.css`
  - `gui/default/assets/css/overrides.css`
  - `gui/default/syncthing/core/syncthingController.js`
- **التفاصيل المعمارية:**
  - إضافة شريط بطاقات تلخيصي مدمج أعلى صف المجلدات والأجهزة (`st-telemetry-strip` بنظام CSS Grid متجاوب 4 أعمدة على سطح المكتب، عمودين على الأجهزة اللوحية، وعمود واحد مضغوط على الجوال):
    1. **حالة التزامن الكلية:** عدد المجلدات المتزامنة مقابل التي قيد المزامنة/تحتاج تدخلاً، مع أيقونة دلالية.
    2. **معدل النقل اللحظي:** التنزيل (`connectionsTotal.inbps`) والرفع (`connectionsTotal.outbps`) بأرقام ثابتة العرض `tabular-nums` وزر تبديل الوحدات المباشر (`toggleUnits()`).
    3. **الأجهزة المتصلة:** `connectedCount / totalRemoteDevices` مع مؤشر حالة فوري.
    4. **التخزين المحلي ووضع الخلفية:** إجمالي الملفات والحجم (`localStateTotal`) وحالة `Always-On` / `Service`.
  - إضافة منطقة تنبيهات موحدة (`aria-live="polite"`) تبرز الأخطاء وطلبات الاقتران الجديدة (`pendingDevices` / `pendingFolders`) ببطاقات واضحة ومرتفعة التباين.
- **التحقق والاختبار:**
  - `go run build.go assets`
  - مراجعة الشريط في الثيمات الأربعة (`default`, `light`, `dark`, `black`) وعلى دقات `1440px` و`768px` و`375px`، والتأكد من عدم حدوث اهتزاز تخطيطي (CLS = 0) عند تغير الأرقام.

### المرحلة 1.2: تطوير بطاقات المجلدات والأجهزة وأزرار الإجراءات السريعة (Cards & Drawers)
- **الملفات المستهدفة:**
  - `gui/default/index.html`
  - `gui/default/assets/css/overrides.css`
  - `gui/default/syncthing/core/syncthingController.js`
- **التفاصيل المعمارية:**
  - إعادة تنسيق ترويسة بطاقات المجلدات والأجهزة (`button.panel-heading`) باستخدام **Flexbox** (`min-width: 0` لعناوين قابلة للاقتطاع بنظافة) بدلاً من تداخل `pull-right` و`panel-icon`.
  - إضافة شريط تقدم مصغر مدمج وشارة حالة دلالية (`panel-status`) + أزرار إجراء سريع متاحة عند الفتح بتوزيع `display: flex; flex-wrap: wrap; gap: 8px;` يزيل تراكم أزرار `pull-left` و`pull-right` على الشاشات الضيقة.
  - إضافة فلاتر/بحث سريع أعلى قائمة المجلدات والأجهزة (`folderSearchQuery` / `deviceSearchQuery`) يظهر تلقائياً عند وجود أكثر من 4 عناصر لتسريع الوصول في البيئات الكبيرة.
- **التحقق والاختبار:**
  - اختبار فتح/طي البطاقات، استمرار عمل `lazyCollapseDirective.js`، اختبار أزرار `Pause`/`Rescan`/`Versions`/`Edit`، وفحص التجاوب عبر أدوات المطور.

### المرحلة 1.3: توحيد النوافذ المنبثقة وتحسين تجربة الجوال وإمكانية الوصول (`web-design-guidelines`)
- **الملفات المستهدفة:**
  - `gui/default/syncthing/folder/editFolderModalView.html`
  - `gui/default/syncthing/settings/settingsModalView.html`
  - `gui/default/syncthing/settings/advancedSettingsModalView.html`
  - `gui/default/syncthing/transfer/neededFilesModalView.html`
  - `gui/default/syncthing/transfer/failedFilesModalView.html`
  - `gui/default/syncthing/transfer/remoteNeededFilesModalView.html`
  - `gui/default/syncthing/transfer/localChangedFilesModalView.html`
  - `gui/default/syncthing/folder/restoreVersionsModalView.html`
  - `gui/default/syncthing/core/connectivityStatusModalView.html`
  - `gui/default/syncthing/core/logViewerModalView.html`
  - `gui/default/syncthing/core/aboutModalView.html`
  - `gui/default/assets/css/overrides.css`
- **التفاصيل المعمارية:**
  - توحيد تخطيط النوافذ المنبثقة: `overscroll-behavior: contain` داخل `.modal-body`، ترويسات تبويبات قابلة للتمرير الأفقي على الجوال (`.nav-tabs` scrollable بدون كسر السطر)، وتجميع الإعدادات داخل بطاقات `.st-form-section` متناسقة.
  - تطبيق قائمة `web-design-guidelines`:
    - إضافة `aria-label` لجميع الأزرار الأيقونية، و`aria-hidden="true"` للأيقونات الزخرفية.
    - ضمان حجم هدف لمس لا يقل عن `44x44px` على الشاشات الصغيرة (`@media (pointer: coarse)` / `max-width: 768px`) وتطبيق `touch-action: manipulation`.
    - تعطيل التصحيح الإملائي `spellcheck="false"` و`autocomplete="off"` على حقول المعرّفات، المسارات، العناوين، ومفاتيح API.
- **التحقق والاختبار:**
  - تدقيق جميع القوالب مقابل قواعد `web-design-guidelines`، وبناء الأصول عبر `go run build.go assets`.

---

## المحور الثاني: دعم اللغة العربية الكامل والاحترافي (Full Arabic Localization & RTL Excellence)

### المرحلة 2.1: إغلاق فجوات الترجمة العربية بنسبة 100% وتوحيد المعاملات
- **الملفات المستهدفة:**
  - `gui/default/assets/lang/lang-en.json`
  - `gui/default/assets/lang/lang-ar.json`
  - `gui/default/assets/lang/prettyprint.js` *(التحقق من عرض "العربية" بوضوح)*
- **التفاصيل المعمارية:**
  - ترجمة المفاتيح الثلاثة الناقصة من القاموس الأساسي (`Maximum total size of versioned files...`, `The maximum size must be...`, `theme`).
  - إضافة وترجمة جميع المفاتيح الـ `33` المرصودة في القوالب الجديدة والقائمة (بما فيها مفاتيح `Background & Startup`، `Always-On`، `Windows Service`، `Force Shut Down`، ومفاتيح المحورين الثالث والرابع الجديدة: الاقتران السريع والنسخ الاحتياطي والاستعادة) إلى كلٍ من `lang-en.json` و`lang-ar.json`.
  - تدقيق جميع سلاسل `lang-ar.json` (`560+` مفتاحاً) لضمان توحيد المصطلحات التقنية وصحة متغيرات الاستبدال (`{%...%}` vs `{{...}}`) في `angular-translate` ومنع أي تداخل نصي أو أخطاء ترجمة آلية قديمة (مثل تصحيح "تقدم" لزر `Apply` إلى "تطبيق"، و"يلزم الاستيثاق" إلى صياغة واضحة مثل "مطلوب تسجيل الدخول").
- **التحقق والاختبار:**
  - تشغيل سكريبت فحص Node/Go يتحقق من: صلاحية JSON، عدم وجود أي مفتاح في `lang-en.json` أو القوالب مفقود أو فارغ في `lang-ar.json`، وتطابق أسماء المتغيرات المستبدلة.

### المرحلة 2.2: إتقان تخطيط RTL والخطوط العربية والأيقونات الاتجاهية
- **الملفات المستهدفة:**
  - `gui/default/assets/css/tokens.css`
  - `gui/default/assets/css/overrides.css`
  - `gui/default/assets/css/tree.css`
  - `gui/default/syncthing/core/localeService.js`
  - `gui/default/index.html`
- **التفاصيل المعمارية:**
  - **الخطوط والتباعد العربي في `tokens.css` و`overrides.css`:**
    - ضبط قواعد `[dir="rtl"]` لتعزيز الخطوط العربية (`"Segoe UI", "Noto Sans Arabic", "Cairo", Tahoma, Arial`) ورفع `line-height` المريح للنصوص العربية (`1.65`) وإلغاء `letter-spacing` السالب على العناوين العربية (`letter-spacing: 0`) لمنع تداخل الحروف المتصلة.
  - **الأيقونات والعناصر الاتجاهية:**
    - عكس الأيقونات الاتجاهية في RTL (`fa-sign-out`, `fa-level-down`, شريط الإدخال `.input-group-btn`، أسهم الترقيم `.pagination`، وأزرار `.btn-group`) دون عكس الأيقونات غير الاتجاهية (مثل `fa-check`, `fa-qrcode`, `fa-refresh`).
  - **مكونات `Fancytree` و`daterangepicker` و`Modals`:**
    - ضبط محاذاة مستويات الشجرة والفراغات البادئة في `tree.css` تحت `[dir="rtl"]`، وعكس اتجاه القوائم المنسدلة (`.dropdown-menu`, `li[language-select]`) وحواف الأزرار في `.input-group`.
  - **حماية القيم التقنية (Bidi Isolation):**
    - تطبيق `direction: ltr; unicode-bidi: isolate;` على مسارات الملفات، عناوين IP/TCP/QUIC، أسماء المجلدات التقنية، ومفاتيح API، ومعرّفات الأجهزة، ونسب التقدم (`%`) داخل الجداول العربية.
- **التحقق والاختبار:**
  - التبديل الحي للغة إلى `ar` وفحص كل الشاشات والنوافذ (الإعدادات، إضافة جهاز، تعديل مجلد، استعادة الإصدارات `Fancytree`، السجلات) للتأكد من اكتمال التعريب وسلامة الاتجاه.

---

## المحور الثالث: تطوير وتحسين طريقة إضافة الأجهزة وربطها (Streamlined Device Pairing & Discovery UX)

### المرحلة 3.1: تعزيز API الاكتشاف ومعلومات الأجهزة القريبة
- **الملفات المستهدفة:**
  - `lib/api/api.go` (`getSystemDiscovery`)
  - `lib/api/api_test.go`
- **التفاصيل المعمارية:**
  - الإبقاء على التوافق التام مع مخرجات `GET /rest/system/discovery` الحالية (`map[string]discover.CacheEntry`)، مع إمكانية إضافة نقطة مساعدة أو توسيع البيانات الوصفية عبر `GET /rest/cluster/pending/devices` و`GET /rest/system/discovery?enriched=true` (أو دمجها في الواجهة) لإرجاع: معرّف الجهاز المنسق، العناوين المكتشفة مع نوعها (`LAN` vs `WAN/Relay`)، وقت آخر ظهور (`seen`)، واسم الجهاز إذا أعلن عنه عبر `pendingDevices`.
- **التحقق والاختبار:**
  - اختبار وحدة في `lib/api/api_test.go` للتحقق من رجوع البيانات المكتشفة مع الحفاظ على التوافقية العكسية لـ `/rest/system/discovery`.

### المرحلة 3.2: واجهة الاقتران الذكي، الاكتشاف الفوري، والمعالج المبسط
- **الملفات المستهدفة:**
  - `gui/default/syncthing/device/editDeviceModalView.html`
  - `gui/default/syncthing/device/idqrModalView.html`
  - `gui/default/syncthing/core/validDeviceidDirective.js`
  - `gui/default/syncthing/core/syncthingController.js`
  - `gui/default/assets/css/overrides.css`
- **التفاصيل المعمارية:**
  1. **بطاقات الاكتشاف الفوري (One-Click Nearby Discovery):**
     - استبدال القائمة النصية البسيطة لـ `discoveryUnknown` في `editDeviceModalView.html` ببطاقات تفاعلية تعرض: `identicon` الجهاز، الاسم المقترح (إن وُجد في `pendingDevices`)، المعرّف المختصر + الكامل، شارة `LAN` أو `Discovered`، وزر **"Pair / إقران فوري"** (`selectDiscoveredDevice(id)`).
     - عند النقر على الزر: تعبئة `deviceID` وتمريره عبر `deviceEditor.deviceID.$setViewValue(id)` + `$render()` لتشغيل التحقق الفوري تلقائياً، وتعبئة الاسم والعناوين المقترحة إن رغِب المستخدم.
  2. **التحقق الذكي وتنظيف اللصق في `validDeviceidDirective.js`:**
     - إضافة `$formatters` بجانب `$parsers` لكي يعمل التحقق عند التعبئة البرمجية أيضاً.
     - تنظيف النص الملصوق تلقائياً من المسافات الزائدة والأسطر الجديدة والرموز غير الصالحة مع تنسيق بصري مريح، وإضافة `$timeout` debounce (~180ms) لطلبات `GET /rest/svc/deviceid` مع عرض شارة حالة فورية (`✓ معرّف صالح` / `✗ تنسيق غير صحيح` / `! مضاف مسبقاً`).
  3. **تنظيم معالج الإضافة المبسط (Guided Pairing):**
     - في وضع إضافة جهاز جديد (`editingDeviceNew()` أو `new-pending`): جمع **الخطوة الأساسية السريعة** في التبويب الرئيسي (بطاقات الاكتشاف القريبة + استيراد ملف تعريف الاتصال + حقل Device ID + الاسم + قائمة اختيار المجلدات المشتركة فوراً مع زر Select All)، ووضع الإعدادات التقنية النادرة (العناوين الثابتة، الضغط، عدد الاتصالات، حدود السرعة، Introducer، Untrusted) داخل قسم/تبويب **Advanced Options** قابل للطي.
  4. **تحسين نافذة `Show ID` (`idqrModalView.html`):**
     - إبراز رمز QR، زر نسخ فوري بحالة تأكيد ("تم النسخ")، وزر **تنزيل/مشاركة ملف تعريف الاتصال** (المربوط بالمحور الرابع).
- **التحقق والاختبار:**
  - `node --check gui/default/syncthing/core/validDeviceidDirective.js` و`syncthingController.js`
  - `go run build.go assets`
  - اختبار يدوي لإضافة جهاز بلصق معرّف بمسافات/أسطر جديدة، واختبار النقر على جهاز مكتشف، والتحقق من تفعيل/تعطيل زر الحفظ ومشاركة المجلدات في نفس النافذة.

---

## المحور الرابع: تحسين النسخ الاحتياطي للاتصال والإعدادات واستعادتها (Connection & Configuration Backup/Restore)

### المرحلة 4.1: حزمة النسخ الاحتياطي الآمنة واللقطات التلقائية في Go (`lib/backup`)
- **الملفات المستهدفة:**
  - `lib/backup/backup.go` *(حزمة جديدة)*
  - `lib/backup/crypto.go` *(حزمة جديدة — التشفير الاختياري `PBKDF2-SHA256` + `AES-256-GCM`)*
  - `lib/backup/backup_test.go` *(اختبارات وحدة شاملة: إنشاء، تشفير/فك تشفير، حماية Zip-Slip، رفض الأرشيف التالف)*
- **التفاصيل المعمارية والأمنية (`golang-pro` + `golang-security`):**
  - **محتويات الحزمة (`.zip` القياسي أو `.stbackup` المشفر):**
    - `manifest.json`: إصدار التنسيق، `createdAt`، `syncthingVersion`، `deviceID`، قائمة الملفات مع بصمة `SHA-256` لكل ملف.
    - `config.xml`: نسخة متسقة من الإعدادات (مع إتاحة خيار `includeHTTPSCerts` عند الحاجة).
    - `cert.pem` و`key.pem`: شهادة ومفتاح الجهاز لضمان **بقاء Device ID كما هو تماماً** بعد الاستعادة أو النقل لجهاز جديد.
  - **التشفير بكلمة مرور اختيارية:**
    - عند تزويد كلمة مرور، يُغلف أرشيف `.zip` داخل غلاف ثنائي موثّق (`STBK1` magic + 16-byte random salt + PBKDF2-HMAC-SHA256 `600,000` iterations + 12-byte random nonce + `AES-256-GCM`). الاعتماد على `golang.org/x/crypto/pbkdf2` الموجودة مسبقاً في `go.mod` دون إضافة أي حزم خارجية.
  - **أمان الاستعادة (Defense in Depth):**
    - تحديد سقف حجم الرفع (مثلاً `16 MiB`).
    - قائمة بيضاء صارمة لأسماء الملفات (`manifest.json`, `config.xml`, `cert.pem`, `key.pem`, `https-cert.pem`, `https-key.pem`) ورفض أي مسارات متداخلة أو `..` (`filepath.IsLocal`).
    - التحقق في الذاكرة أولاً من سلامة XML عبر `config.ReadXML` ومطابقة `tls.X509KeyPair(certBytes, keyBytes)` وصحة بصمات `SHA-256` قبل تعديل أي ملف على القرص.
    - **لقطة أمان تلقائية قبل الاستعادة (Pre-Restore Snapshot):** حفظ لقطة تلقائية للحالة الحالية داخل `DataBaseDir/backups/` قبل أي كتابة.
    - الكتابة الذرية للملفات باستخدام `osutil.CreateAtomic` بصلاحيات `0600` للمفاتيح الخاصة.
  - **اللقطات التلقائية المحلية (Automated Local Snapshots):**
    - مدير لقطات في `lib/backup` يحفظ نسخاً مضغوطة في `filepath.Join(locations.GetBaseDir(locations.DataBaseDir), "backups")` مع سياسة احتفاظ ذكية (Retention: آخر `N` نسخ، افتراضياً `10`، قابلة للضبط في `OptionsConfiguration`).
- **التحقق والاختبار:**
  - `go test ./lib/backup/...` (اختبار التصدير المشفر/غير المشفر، فشل كلمة المرور الخاطئة، رفض Zip-Slip، التحقق من بقاء Device ID بعد الاستعادة في `t.TempDir()`).

### المرحلة 4.2: تكامل التكوين وواجهات REST API للنسخ الاحتياطي وملفات التعريف (`lib/config` و`lib/api`)
- **الملفات المستهدفة:**
  - `lib/config/optionsconfiguration.go` *(إضافة `BackupRetentionCount int` و`AutoBackupEnabled bool` مع قيم افتراضية آمنة)*
  - `lib/config/config_test.go`
  - `lib/api/api.go`
  - `lib/api/api_backup.go` *(جديد)*
  - `lib/api/api_backup_test.go` *(جديد)*
- **التفاصيل المعمارية:**
  - ربط خطاف لقطة تلقائية عند حفظ تعديلات التكوين الكبرى (تغيير الأجهزة/المجلدات) بفاصل تهدئة (Cooldown) حتى لا تمتلئ اللقطات عند التعديلات المتتالية.
  - نقاط النهاية الجديدة على `restMux` (محمية بالكامل بـ Auth + CSRF):
    1. `POST /rest/system/backup/export`: يستقبل `{ "passphrase": string, "includeHttps": bool }` ويعيد تحميل ملف `.zip` أو `.stbackup`.
    2. `POST /rest/system/backup/restore`: يستقبل الحزمة + كلمة المرور الاختيارية (مع `http.MaxBytesReader`)، يتحقق منها، ينشئ لقطة أمان مسبقة، يكتب الملفات ذرياً، ويعيد `{ "ok": true, "restartRequired": true, "deviceID": ... }` ثم يشغّل إعادة تشغيل منظمة (`svcutil.ExitRestart`) لتفعيل الشهادة والتكوين المستعادين.
    3. `GET /rest/system/backup/snapshots`: يسرد اللقطات المحلية (الاسم، التاريخ، الحجم، Device ID، سبب الإنشاء).
    4. `POST /rest/system/backup/snapshots`: ينشئ لقطة يدوية فورية.
    5. `POST /rest/system/backup/snapshots/restore` و`DELETE /rest/system/backup/snapshots`: استعادة فورية من لقطة محلية أو حذف لقطة قديمة.
    6. `GET /rest/system/profile`: يُصدّر **ملف تعريف الاتصال العام فقط** (`.syncthing-profile.json`: `{ "version": 1, "deviceID": ..., "name": ..., "addresses": [...], "createdAt": ... }` — بدون أي مفاتيح خاصة أو كلمات مرور!).
- **التحقق والاختبار:**
  - `go test ./lib/config/... ./lib/api/...`

### المرحلة 4.3: أوامر سطر الأوامر (`syncthing backup`) وواجهة الإدارة (`Backup & Recovery` UI)
- **الملفات المستهدفة:**
  - `cmd/syncthing/backup.go` *(جديد)*
  - `cmd/syncthing/main.go` *(تسجيل `Backup backupCmd` في `CLI`)*
  - `gui/default/syncthing/settings/settingsModalView.html` *(إضافة تبويب `Backup & Recovery`)*
  - `gui/default/syncthing/core/syncthingController.js`
  - `gui/default/syncthing/device/editDeviceModalView.html` *(زر استيراد `.syncthing-profile.json` عند إضافة جهاز)*
  - `gui/default/syncthing/device/idqrModalView.html` *(زر تنزيل ملف تعريف الاتصال)*
- **التفاصيل المعمارية:**
  - **أوامر CLI (`golang-cli`):**
    - `syncthing backup export --out=... [--passphrase=...]`
    - `syncthing backup restore --in=... [--passphrase=...]` (يعمل حتى لو كانت الخدمة متوقفة!)
    - `syncthing backup list`
  - **واجهة الويب:**
    - تبويب **Backup & Recovery** في الإعدادات يحتوي على:
      - بطاقة **Export Identity & Config Bundle** (مع خيار كلمة مرور التشفير وتحذير أمني واضح لحماية المفتاح الخاص).
      - بطاقة **Restore from Bundle** (اختيار ملف `.zip`/`.stbackup` + كلمة المرور + معاينة/تأكيد وإعادة التشغيل التلقائي).
      - جدول **Local Automatic Snapshots** مع زر "إنشاء لقطة الآن" وأزرار "استعادة" و"حذف" لكل لقطة، وإعداد تفعيل اللقطات التلقائية وعدد النسخ المحتفظ بها.
    - في نافذة **Add Device**: زر "استيراد ملف تعريف الاتصال (`.syncthing-profile.json`)" يملأ `deviceID` و`name` و`addresses` تلقائياً ويشغل التحقق فوراً.
- **التحقق والاختبار:**
  - `go vet ./...`
  - `go test ./lib/backup/... ./lib/config/... ./lib/api/... ./lib/osutil/... ./cmd/syncthing/...`
  - `go run build.go assets` ثم `go run build.go build`
  - اختبار CLI: `.\syncthing.exe backup export` ثم `.\syncthing.exe backup list` واختبار الاستعادة في مسار `--home` مؤقت معزول للتحقق من تطابق Device ID 100%.

---

## ملخص المراحل الزمنية للتنفيذ (Execution Roadmap)

| المرحلة | النطاق | المخرجات الرئيسية | التحقق الأساسي |
| :--- | :--- | :--- | :--- |
| **1** | المحور الأول (1.1 – 1.3) | Telemetry Strip + بطاقات وأزرار محسّنة + توحيد Modals و`web-design-guidelines` | `go run build.go assets` + فحص 4 ثيمات |
| **2** | المحور الثاني (2.1 – 2.2) | ترجمة 100% في `lang-ar.json` + خطوط وتباعد وأيقونات RTL و`Fancytree` | فحص JSON/المفاتيح + فحص واجهة `ar` |
| **3** | المحور الثالث (3.1 – 3.2) | بطاقات الاكتشاف الفوري + معالج الاقتران المبسط + التحقق الذكي لـ Device ID | `go test ./lib/api/...` + `node --check` + `build.go assets` |
| **4** | المحور الرابع (4.1 – 4.3) | حزمة `lib/backup` + التشفير `AES-GCM` + API + CLI + تبويب `Backup & Recovery` + Profiles | `go vet ./...` + `go test` + `go run build.go build` + اختبار `--home` معزول |

---

**الحالة:** الخطة جاهزة ومفحوصة بالكامل بانتظار موافقتك للبدء بالمرحلة الأولى (أو تحديد التعديلات المطلوبة قبل التنفيذ).
