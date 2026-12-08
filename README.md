<div align="center">

<a href="https://github.com/Amr603241/Sync-DS">
  <img src="docs/images/sync-ds-logo-horizontal.svg" alt="Sync DS — فضاء البيانات (Data Space)" width="440" />
</a>

<h3>منصة المزامنة الخاصة من نظير إلى نظير — واجهة مساحة عمل عصرية، عربية RTL أصيلة، وأمان مؤسسي مشفر</h3>
<p><strong>Sync DS (Data Space)</strong> — Private Peer-to-Peer File Synchronization Platform Powered by Syncthing</p>

<p>
  <a href="https://github.com/Amr603241/Sync-DS/releases">
    <img src="https://img.shields.io/github/v/release/Amr603241/Sync-DS?include_prereleases&style=for-the-badge&color=1D4ED8&label=Latest%20Release" alt="Latest Release" />
  </a>
  <a href="https://github.com/Amr603241/Sync-DS/actions/workflows/release.yml">
    <img src="https://img.shields.io/github/actions/workflow/status/Amr603241/Sync-DS/release.yml?style=for-the-badge&label=Build%20Status" alt="Build Status" />
  </a>
  <a href="LICENSE">
    <img src="https://img.shields.io/badge/License-MPL--2.0-0891B2?style=for-the-badge" alt="License: MPL-2.0" />
  </a>
  <a href="go.mod">
    <img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=for-the-badge&logo=go&logoColor=white" alt="Go 1.27" />
  </a>
  <img src="https://img.shields.io/badge/Platform-Windows%20%7C%20Linux%20%7C%20macOS-0F172A?style=for-the-badge" alt="Platform: Windows / Linux / macOS" />
</p>

<p>
  <a href="#نظرة-عامة">نظرة عامة</a> &bull;
  <a href="#معرض-الواجهة-الحية">معرض الواجهة</a> &bull;
  <a href="#المميزات-الرئيسية">المميزات الرئيسية</a> &bull;
  <a href="#التنزيل-والتثبيت-السريع">التنزيل والتثبيت</a> &bull;
  <a href="#english-overview">English Overview</a> &bull;
  <a href="#المطوّر-والترخيص">الترخيص</a>
</p>

<br />

<img src="docs/images/dashboard-overview-light.png" alt="Sync DS v5.0 Workspace Overview — Light Theme" width="100%" />

</div>

---

## نظرة عامة

**Sync DS — فضاء البيانات (Data Space)** هو محرك مزامنة ملفات مستمر وخاص بين أجهزتك مباشرةً (**Peer-to-Peer**) عبر بروتوكول TLS مشفر دون وسيط سحابي مركزي أو حدود تخزين مفروضة.

### جديد الإصدار `v6.0.0-ds.1`
- **إصلاح التحديث التلقائي وتوقيع الإصدارات:** توقيع تشفيري رسمي بـ ECDSA (`release.sig`) مع تحقق احتياطي آمن عبر `SHA256SUMS`، وزر **التحديث بنقرة واحدة** مع إعادة تشغيل خدمة Windows تلقائياً.
- **واجهة مساحة عمل جديدة بالكامل (`Design Tokens 3.0`):** شريط جانبي قابل للطي، شريط أوامر علوي، و6 صفحات مستقلة (`Dashboard`، `Folders Grid/Table`، `Devices & Live Topology`، `Security & Vault`، `Network & Storage Lab`، و`Unified Settings`).
- **محرك النقل التوربيني (`Turbo Transfer Mode`):** ضبط فوري للتوازي الديناميكي (`NVMe/SSD/HDD`)، والضغط الذكي، وتعدد التدفقات (`6` اتصالات).
- **الاقتران الفوري الموحد ومعالج المجلد في خطوتين:** ربط سريع برمز 6 أرقام أو اكتشاف LAN أو `STINV1 + QR`، وإضافة المجلدات في خطوتين فقط مع قوالب `.stignore` و`Vault Guard`.

### جديد الإصدار `v5.2.0-ds.1`
- **واجهة موحدة 100% (`Design Tokens 2.0`):** تحديث كافة المودالات والبطاقات وخريطة الشبكة وبطاقة الجهاز الحالي مع دعم كامل للعربية (`RTL`) وأوضاع `Light` / `Dark` / `Black OLED` والجوال (`375px`).
- **ترقية الميزات اليومية (`Ctrl+K v2` و`.stbackup Dry-Run`):** فلاتر بادئات ومعاينة فورية في البحث الشامل، معاينة حزمة `.stbackup` قبل الاستعادة، وتنبيه تأخر النسخ الاحتياطي التلقائي.
- **قوالب التنبيهات وتدقيق الأمان:** قوالب `Telegram` (`Markdown`/`HTML`) والبريد، وأحداث دقيقة، وبحث وتصفية وتصدير `CSV`/`JSONL` لسجل التدقيق.
- **4 قدرات مؤسسية جديدة:** توجيه وأرشفة الملفات الذكية (`.starchive`)، تقارير صحة الأسطول الدورية (`Fleet Digest`)، قفل المجلدات الحساسة (`Vault Guard` برمز `Admin PIN`)، ومختبر الشبكة والتخزين الموحد (`Network & Storage Lab`).

يركّز إصدار **v5.1** على **إعادة التصميم الموحدة والاتصال المتعدد والميزات الإنتاجية المتقدمة**:
- بطاقات زجاجية/حدودية موحّدة (`Unified Hairline/Glass Cards`) وتبويبات مقطعة عصرية (`Segmented Pill Tabs`) بتوافق كامل مع العربية (`RTL`) والإنجليزية (`LTR`) والثيمات (`Auto` / `Light` / `Dark` / `Black OLED`).
- **تتبع تعدد المسارات وتثبيت المسار الأسرع (`Multi-Link Failover`)** و**طبيب الاتصال بضغطة واحدة (`1-Click Connection Doctor`)** واقتران **6 أرقام عبر `WAN/Relay`**.
- **معالج إنشاء المجلد الذكي من 3 نقرات** مع اقتراح المسار التلقائي و**استنساخ المجلدات (`Clone`)**.
- **سجل إصدارات الملفات المرئي (`Version Timeline & Compare`)** مع مقارنة الفروق النصية واستعادة النسخ بنقرة واحدة، و**جدولة المزامنة الذكية ووضع الخمول (`Idle-Only`)**، و**مؤشر صحة المزامنة `0–100%`** مع الإصلاح التلقائي، و**ملاحظات الأقران وطلب المزامنة العاجلة (`ALPN syncds-note/1`)**.

كما يضم من **v5.0**: خريطة الشبكة الحية (`Live Topology`)، بث حي للملفات الجارية مع حلقة تقدم على أيقونة التبويب (`Favicon`)، تشخيص NAT وترقية التتابع للاتصال المباشر، موازنة تلقائية للتخزين (`NVMe/SSD/HDD`) وضغط `Smart Auto` التكيفي، اختبار السرعة والكمون `P2P Benchmark`، ومستكشف المجلدات المرئي.

---

## معرض الواجهة الحية

<table>
  <tr>
    <td width="50%" align="center" valign="top">
      <strong>الوضع الداكن ولوحة عمليات الأسطول الحي (<code>Operations Fleet</code>)</strong><br />
      <img src="docs/images/dashboard-overview-dark.png" alt="Sync DS Dark Theme with Operations Fleet Telemetry" />
    </td>
    <td width="50%" align="center" valign="top">
      <strong>الواجهة العربية الكاملة (<code>RTL</code>) وإدارة المجلدات</strong><br />
      <img src="docs/images/dashboard-arabic-rtl.png" alt="Sync DS Full Arabic RTL Workspace and Folders View" />
    </td>
  </tr>
  <tr>
    <td width="50%" align="center" valign="top">
      <strong>معالج الاقتران الفوري (<code>STINV1</code> + <code>QR Code</code>)</strong><br />
      <img src="docs/images/quick-add-wizard.png" alt="Zero-Friction Add Device Wizard with STINV1 Invite and QR Code" />
    </td>
    <td width="50%" align="center" valign="top">
      <strong>تصميم الجوال المتجاوب وشريط الـ 5 تبويبات السفلي (<code>390&times;844</code>)</strong><br />
      <img src="docs/images/mobile-responsive.png" alt="Sync DS Responsive Mobile View with 5-Tab Bottom Navigation Dock" width="260" />
    </td>
  </tr>
</table>

---

## المميزات الرئيسية

### 1. خريطة الشبكة الحية وواجهة مساحة العمل (`Workspace App Shell v5.0`)
- **خريطة الشبكة التفاعلية (`Live Topology Map`):** تصور بصري تفاعلي يربط جهازك بالأقران المتصلين والمجلدات المشتركة مع نوع الرابط (`LAN` / `WAN` / `Relay`) والكمون والسرعة، وفاحص العقدة بزر **`Fix & Upgrade Direct`** واختبار **`P2P Speed & Latency Benchmark`** في الذاكرة دون كتابة على القرص.
- **بث النقل الحي وتقدم التبويب (`Live Transfer Stream`):** عرض الملفات قيد النقل والانتظار مباشرة مع زر **`Boost Priority`** (`أولوية قصوى`)، ورسم حلقة تقدم ديناميكية على أيقونة التبويب (`Favicon`) وعنوان الصفحة أثناء المزامنة.
- **هيكل منظم بدون تشتيت:** شريط علوي موحّد يتضمن زر الإنشاء السريع **`+ إضافة جديد`** والبحث الشامل **`Ctrl+K`** مع شريط جانبي قابل للطي (**نظرة عامة**، **الخريطة الحية**، **المجلدات**، **الأجهزة**، **الحزم الذكية**، **الأدوات والأمان**) وأربعة ثيمات (`Auto` / `Light` / `Dark` / `Black OLED`) وتعريب عربي `RTL` كامل وشريط جوال سفلي من 5 تبويبات.

### 2. الأداء التكيفي ومستكشف المجلدات والاقتران السريع (`Smart Engine & v5.0 Wizards`)
- **اقتران فوري برمز 6 أرقام (`6-Digit Quick Pair PIN`):** توليد رمز مؤقت صالح لمدة 5 دقائق ببث محلي مملح آمن (`ALPN syncds-pair/1`) مع حماية من التخمين التلقائي، إلى جانب رمز الدعوة **`STINV1-...`** ورمز **`QR`** والأجهزة القريبة على الشبكة.
- **مستكشف المجلدات المرئي والسحب والإفلات (`Visual Folder Picker & Dropzone`):** استعراض الأقراص والمجلدات بصرياً من المتصفح مع فحص استباقي للحجم واقتراح استبعادات ذكية (`.stignore` مثل `node_modules` و`target` و`.git`) ودعم إسقاط المجلد مباشرة في النافذة.
- **حزم المجلدات الذكية (`Smart Folder Bundles`):** تجميع عدة مجلدات في حزمة واحدة ومشاركتها مع الأجهزة بنقرة واحدة، مع زر فتح المجلد المحلي الآمن.
- **الضبط التلقائي للتخزين والشبكة (`Auto Storage & Network Tuning`):** كشف نوع القرص (`NVMe`/`SSD`/`HDD`) وملف الشبكة (`office_lan`/`home`/`metered`) لضبط التوازي والضغط التكيفي (`Smart Auto` باستخدام LZ4 للبيانات القابلة للضغط فقط).

### 3. الأمان المؤسسي، النسخ الاحتياطي، والتدقيق
- **قفل اللوحة وصلاحيات `Admin / Viewer RBAC`:** قفل رقمي مشفر بـ `bcrypt` مع عدّاد خمول، وصلاحية **مشاهد للقراءة فقط (`Viewer`)** تمنع تعديل الإعدادات أو المجلدات (`403 Forbidden`) وتسجّل أي محاولة مرفوضة.
- **سجل تدقيق مقاوم للتلاعب (`audit-syncds.jsonl`):** تسلسل تجزئة مترابط `SHA-256 Hash Chain` يوثّق العمليات الحساسة مع حجب الأسرار وإمكانية التحقق والتصدير.
- **معالج التشفير من طرف إلى طرف (`E2EE`):** توليد وتطبيق كلمات مرور تشفير قوية للأجهزة غير الموثوقة مع مؤشر قوة المفتاح.
- **النسخ الاحتياطي المشفر (`.stbackup`):** تصدير واستعادة الإعدادات ومفاتيح الهوية (`PBKDF2-SHA256` + `AES-256-GCM`) مع فحص سلامة SHA-256، لقطات أمان تلقائية قبل الاستعادة، وجدولة نسخ دوري.
- **مدير التعارضات، إحصائيات 30 يوماً، والتنبيهات:** معالجة ملفات `.sync-conflict-*` بمقارنة الحجم والتاريخ، رسوم بيانية `SVG` لحجم المزامنة، وتنبيهات فورية عبر **Telegram** و**Webhook HMAC-SHA256** و**SMTP Email**.

### 4. نظام Windows: المثبّت، الخدمة، أيقونة شريط المهام، والترقيات
- **مثبّت Windows مستقل (`sync-ds-setup.exe`):** ملف تنفيذي واحد بدون اعتماديات خارجية يفك التثبيت إلى `C:\Program Files\SyncDS`، يضبط أذونات `LocalSystem`، يزيل قواعد `Block` المتعارضة ويفتح منافذ الجدار الناري (`22000` / `21027` / `8384`)، ويثبّت الخدمة وأيقونة شريط المهام (`HKLM` عبر الجلسات)، مع دعم `/SILENT` و`/VERYSILENT` و`/UNINSTALL`.
- **خدمة خلفية دائمة (`SyncDS`) وأيقونة أصلية (`sync-ds tray`):** إدارة وتشخيص أسباب التوقف من `Event Log`، أيقونة شريط مهام خفيفة بـ Win32 API لإدارة الخدمة والمزامنة ونسخ `STINV1` وفحص التحديثات.
- **حزمة نشر الأسطول (`SyncDS-Deploy.ps1`) و`sync-ds doctor`:** توليد سكربت تهيئة ونشر جماعي للأجهزة الجديدة، وفحص شامل للمنافذ (`Hyper-V` / العمليات المتعارضة) والقرص والجدار الناري.
- **ترقية ذاتية موقّعة بـ ECDSA بدون تعارض أقفال Windows:** تنزيل وتحديث مباشر مع تجاوز تلقائي لملفات `.old` المقفولة من عمليات شريط المهام السابقة وتنظيفها عند الإقلاع.

---

## التنزيل والتثبيت السريع

### 1. حزم التنزيل الرسمية ([صفحة الإصدارات Releases](https://github.com/Amr603241/Sync-DS/releases))

| المنصة | الملف | الوصف |
| :--- | :--- | :--- |
| **Windows (x64) — الموصى به** | `sync-ds-setup-windows-amd64-v4.1.1-ds.1.exe` | مثبّت مستقل بنقرة واحدة (الخدمة + الجدار الناري + أيقونة النظام + اختصارات التثبيت/الإزالة) |
| **Windows (x64) محمول** | `sync-ds-windows-amd64-v4.1.1-ds.1.zip` | نسخة محمولة مباشرة (`sync-ds.exe`) بدون تثبيت |
| **Windows (ARM64) محمول** | `sync-ds-windows-arm64-v4.1.1-ds.1.zip` | لأجهزة Windows ARM64 |
| **Linux (amd64 / arm64)** | `sync-ds-linux-*-v4.1.1-ds.1.tar.gz` | حزمة تشغيل مباشرة لخوادم وسطح مكتب Linux |
| **macOS (Universal / Apple Silicon)** | `sync-ds-macos-*-v4.1.1-ds.1.zip` | حزمة تشغيل لنظام macOS |

### 2. التثبيت الصامت للمثبّت (Windows)

```powershell
# التثبيت التفاعلي أو الصامت مع مجلد بيانات مشترك على النظام
.\sync-ds-setup-windows-amd64-v4.1.1-ds.1.exe /VERYSILENT /DATAMODE=shared
```

### 3. التشغيل المحمول وإدارة خدمة Windows (`CLI`)

```powershell
# التشغيل المباشر وفتح الواجهة على http://127.0.0.1:8384
.\sync-ds.exe

# تثبيت وتشغيل الخدمة الدائمة كمسؤول مع مجلد بيانات مخصص
.\sync-ds.exe service install --service-home="C:\SyncDS\Data" --start

# فحص وإصلاح خدمة Windows وجدار الحماية وأذونات NTFS
.\sync-ds.exe service repair --service-home="shared" --start
.\sync-ds.exe service status

# تشغيل أيقونة شريط المهام في جلسة المستخدم الحالية
.\sync-ds.exe tray
```

> [!TIP]
> إذا وُجد ملف `config.xml` بجانب `sync-ds.exe` دون تمرير `--service-home` أو `--home`، تلتقط الخدمة مسار المجلد المحمول تلقائياً عند التثبيت.

### 4. التشخيص والنسخ الاحتياطي ونشر الأسطول (`CLI`)

```powershell
# فحص شامل للهوية والمنافذ وجدار الحماية والخدمة ومساحة القرص
.\sync-ds.exe doctor
.\sync-ds.exe doctor --json

# تصدير واستعادة النسخة الاحتياطية المشفرة
.\sync-ds.exe backup export --out="D:\Backups\syncds-identity.stbackup" --passphrase="StrongPassword"
.\sync-ds.exe backup restore --in="D:\Backups\syncds-identity.stbackup" --passphrase="StrongPassword" --dry-run
.\sync-ds.exe backup restore --in="D:\Backups\syncds-identity.stbackup" --passphrase="StrongPassword"
.\sync-ds.exe backup list

# توليد سكربت نشر جاهز لتهيئة الأجهزة الجديدة بنقرة واحدة
.\sync-ds.exe deploy-kit generate --out="SyncDS-Deploy.ps1" --service-home="shared"
```

### 5. البناء من المصدر

يتطلب [Go 1.27+](https://go.dev/dl/) و[Node.js](https://nodejs.org/):

```powershell
# إعادة توليد وتضمين أصول الواجهة الرسومية والترجمات
go run build.go assets

# بناء الملف التنفيذي Sync DS
go run build.go build sync-ds
```

---

## English Overview

**Sync DS (Data Space)** is a privacy-first, continuous peer-to-peer file synchronization platform built on the Syncthing engine. Version **v5.0** introduces an **Interactive Live Network Topology Map**, **NAT Diagnosis & Direct Link Upgrade**, **In-Memory P2P Speed & Latency Benchmark**, **Hardware/Network-Adaptive Puller & `Smart Auto` Compression Tuning**, **6-Digit Quick Pair PIN (`syncds-pair/1`)**, a **Visual Folder Picker with Drag & Drop + Smart Auto-Ignore**, **Smart Folder Bundles**, **Live Transfer Stream (`Boost Priority`)**, and **Dynamic Favicon Progress**, alongside full **Arabic RTL & English LTR** support and native Windows tooling.

### Highlights

| Area | Capabilities |
| :--- | :--- |
| **Workspace UI v5.0** | Interactive SVG **Live Topology Map** (`LAN`/`WAN`/`Relay`, NAT advisor, `Fix & Upgrade Direct`, `Benchmark`), **Live Transfer Stream** with `Boost Priority`, dynamic Favicon progress ring, Collapsible Sidebar, `Ctrl+K` Command Palette, 5-tab mobile dock (`Overview`/`Topology`/`Folders`/`Devices`/`Menu`), 4 themes, and 100% `EN`/`AR` RTL localization. |
| **Smart Connectivity & Speed** | Relay-to-Direct connection upgrader + NAT diagnostics, in-memory `P2P Speed & Latency Benchmark`, **Auto Network Profile Switcher** (`office_lan`/`home`/`metered` with 15s hysteresis), hardware-aware storage class tuning (`NVMe`/`SSD`/`HDD` pullers/concurrency), and adaptive **`Smart Auto` LZ4 compression** probing compressibility vs CPU overhead. |
| **Zero-Effort Onboarding** | **6-Digit Quick Pair PIN** (`syncds-pair/1` ALPN + salted LAN beacon with 5-attempt brute-force lock), **Visual Folder Picker & Drag-and-Drop Zone** with **Smart Auto-Ignore** suggestions, **Smart Folder Bundles** (1-click multi-folder device sharing), `STINV1` invites + QR code, and `.syncds-devices.json` roster portability. |
| **Security & Backups** | `bcrypt` PIN Quick Lock with **Admin / Read-Only Viewer RBAC** (`403 Forbidden`), tamper-evident **SHA-256 hash-chained `audit-syncds.jsonl`**, Zero-Trust **E2EE Wizard**, encrypted `.stbackup` bundles (`PBKDF2-SHA256` + `AES-256-GCM`), local snapshots, and scheduled backups. |
| **Operations & Alerts** | Conflict Manager (`.sync-conflict-*` diff & resolve), 30-day SVG Sync Analytics, Smart Disk Guard Pruner, Weekly QoS Bandwidth Schedules (`Snooze 1h`), Port/Hyper-V Conflict Detector, and **Telegram / HMAC-SHA256 Webhook / SMTP** alerts. |
| **Windows Native Tooling** | Pure-Go standalone `sync-ds-setup.exe` (`/SILENT`, `/VERYSILENT`, `/UNINSTALL`), persistent `SyncDS` Windows Service (NTFS ACLs + conflicting firewall `Block` cleanup + `HKLM` tray scope), Win32 `sync-ds tray`, `SyncDS-Deploy.ps1` fleet kit, `sync-ds doctor`, and lock-safe ECDSA self-upgrades. |

### Quick Commands

```powershell
# Run read-only system health diagnostics
.\sync-ds.exe doctor

# Install & start the Windows Service
.\sync-ds.exe service install --service-home="C:\SyncDS\Data" --start

# Build GUI assets and binary from source
go run build.go assets
go run build.go build sync-ds
```

---

## المطوّر والترخيص

- **المطوّر:** عمرو الميدان (**Amr Al-Maidan — فضاء البيانات / Data Space**)
- **مستودع GitHub الرسمي:** [github.com/Amr603241/Sync-DS](https://github.com/Amr603241/Sync-DS)
- **الإبلاغ عن المشكلات والمقترحات:** [GitHub Issues](https://github.com/Amr603241/Sync-DS/issues)
- **الترخيص:** هذا المشروع مفتوح المصدر بموجب ترخيص [Mozilla Public License 2.0 (MPL-2.0)](LICENSE)، ويعتمد في نواته على محرك المزامنة مفتوح المصدر [Syncthing](https://github.com/syncthing/syncthing).
