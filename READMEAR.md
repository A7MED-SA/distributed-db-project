# نظام قواعد البيانات الموزعة

نظام قواعد بيانات موزع مبني بـ Go و Python، يتميز بـ تجزئة البيانات على مستوى الصفوف (Row-Level Hash Sharding)، والنسخ الاحتياطي (Primary/Replica Replication)، واستعلامات Scatter-Gather، وواجهة ويب حديثة — مع PostgreSQL كقاعدة بيانات أساسية.

> **النسخة الإنجليزية:** [README.md](README.md)

---

## فهرس المحتويات

- [نظرة عامة](#نظرة-عامة)
- [معمارية النظام](#معمارية-النظام)
- [مكونات النظام](#مكونات-النظام)
- [الميزات الرئيسية](#الميزات-الرئيسية)
- [هيكل المجلدات](#هيكل-المجلدات)
- [التقنيات المستخدمة](#التقنيات-المستخدمة)
- [المتطلبات المسبقة](#المتطلبات-المسبقة)
- [التثبيت والإعداد](#التثبيت-والإعداد)
- [تشغيل النظام](#تشغيل-النظام)
- [مرجع واجهة البرمجة (API)](#مرجع-واجهة-البرمجة-api)
- [منطق التجزئة والنسخ الاحتياطي](#منطق-التجزئة-والنسخ-الاحتياطي)
- [الإعدادات](#الإعدادات)
- [أوامر Makefile](#أوامر-makefile)
- [خدمات Systemd](#خدمات-systemd)
- [واجهة الويب](#واجهة-الويب)
- [حل المشاكل](#حل-المشاكل)
- [الترخيص](#الترخيص)

---

## نظرة عامة

هذا المشروع يطبق **نظام قواعد بيانات موزع** باستخدام معمارية **النجم (Star Topology)**. تعمل **العقدة المركزية (Master Node)** كبوابة API تستقبل جميع طلبات العملاء، وتوجهها إلى **عُقد العمال (Worker Nodes)** المناسبة بناءً على خوارزمية تجزئة (Hashing)، ثم تجمع النتائج قبل إرسالها للعميل.

يتم **تجزئة البيانات (Sharding)** بين العمال باستخدام **خوارزمية FNV-32a**، مما يعني أن كل صف يُخزّن في عامل محدد يُحدَّد بناءً على قيمة مفتاح التجزئة (Shard Key). ولتحمل الأعطال، كل عملية كتابة يتم **نسخها (Replicate)** إلى عامل ثانوي (Replica).

النظام يدعم **تقنيات متعددة** للعمال (Go و Python)، مما يوضح إمكانية التشغيل البيني في بيئة موزعة.

---

## معمارية النظام

```
┌─────────────────────────────────────────────────────────────────────┐
│                        العميل / واجهة الويب                         │
│                  (متصفح، curl، أي عميل HTTP)                        │
└──────────────────────────────┬──────────────────────────────────────┘
                               │
                               │ طلب HTTP POST
                               ▼
┌─────────────────────────────────────────────────────────────────────┐
│                     العقدة المركزية (Master) - Go                   │
│                    http://localhost:8080                            │
│  ┌─────────────────────────────────────────────────────────────┐   │
│  │  محرك التوجيه     │  مراقب الصحة      │  مخزن البيانات      │   │
│  │  FNV-32a Hash    │  كل 5 ثواني       │  db_metadata.json   │   │
│  │  Scatter-Gather  │  فحص /health      │  محمي بـ Mutex      │   │
│  └─────────────────────────────────────────────────────────────┘   │
│                                                                     │
│  Goroutines + Channels للتواصل المتزامن مع العمال                   │
└──────┬──────────────────┬──────────────────┬────────────────────────┘
       │                  │                  │
       │ HTTP POST        │ HTTP POST        │ HTTP POST
       │ /execute         │ /execute         │ /execute
       ▼                  ▼                  ▼
┌──────────────┐  ┌──────────────┐  ┌──────────────────┐
│ العامل 1 (Go)│  │ العامل 2 (Go)│  │ العامل 3 (Python)│
│ :8081        │  │ :8082        │  │ :8085            │
│              │  │              │  │ FastAPI+psycopg2 │
│ ┌──────────┐ │  │ ┌──────────┐ │  │ ┌──────────────┐ │
│ │ lib/pq   │ │  │ │ lib/pq   │ │  │ │ psycopg2     │ │
│ └────┬─────┘ │  │ └────┬─────┘ │  │ └──────┬───────┘ │
└──────┼────────┘  └──────┼────────┘  └────────┼────────┘
       │                  │                     │
       ▼                  ▼                     ▼
┌──────────────┐  ┌──────────────┐  ┌──────────────────┐
│ PostgreSQL   │  │ PostgreSQL   │  │ PostgreSQL       │
│ المنفذ 5432  │  │ المنفذ 5433  │  │ المنفذ 5434      │
│ db_node1     │  │ db_node2     │  │ db_node3         │
│ (Docker)     │  │ (Docker)     │  │ (Docker)         │
└──────────────┘  └──────────────┘  └──────────────────┘
```

### تدفق البيانات — INSERT (إدراج)

```
العميل ──POST /insert──▶ Master
                         │
                         ├─ Hash(قيمة_التجزئة) → رقم العامل (أساسي)
                         ├─ (رقم_العامل % 3) + 1 → رقم العامل (نسخة)
                         │
                         ├─ Goroutine 1 ──▶ العامل الأساسي ──▶ PostgreSQL
                         └─ Goroutine 2 ──▶ عامل النسخ ──▶ PostgreSQL
                         │
                         ◀─── دمج الردود ───▶ العميل
```

### تدفق البيانات — SELECT (مع shard_value)

```
العميل ──POST /select──▶ Master
                         │
                         ├─ Hash(قيمة_التجزئة) → العامل الأساسي
                         │
                         ├─ إرسال للعامل الأساسي ──▶ PostgreSQL ──▶ النتائج
                         │
                         └─ إذا كان الأساسي معطّل → إرسال لعامل النسخ
                         │
                         ◀─── النتائج ───▶ العميل
```

### تدفق البيانات — SELECT (بدون shard_value / Scatter-Gather)

```
العميل ──POST /select──▶ Master
                         │
                         ├─ Goroutine 1 ──▶ العامل 1 ──▶ النتائج
                         ├─ Goroutine 2 ──▶ العامل 2 ──▶ النتائج
                         └─ Goroutine 3 ──▶ العامل 3 ──▶ النتائج
                         │
                         ◀─── إزالة التكرار + دمج ───▶ العميل
```

---

## مكونات النظام

### العقدة المركزية (Master Node) — Go

| الجانب | التفاصيل |
|--------|----------|
| **اللغة** | Go 1.22 |
| **المنفذ** | 8080 |
| **الدور** | بوابة API، التوجيه، النسخ الاحتياطي، مراقبة الصحة |
| **الملفات الأساسية** | `master-go/main.go`, `master-go/handlers.go`, `master-go/replication.go` |

**المسؤوليات:**
- استقبال جميع طلبات HTTP من العملاء
- تحديد العامل المستهدف عبر تجزئة FNV-32a لقيمة مفتاح التجزئة
- نسخ عمليات الكتابة إلى العامل الأساسي وعامل النسخ باستخدام Goroutines
- تنفيذ استعلامات Scatter-Gather للاستعلامات الواسعة (بدون shard_value)
- مراقبة صحة العمال كل 5 ثوانٍ
- حفظ بيانات قواعد البيانات والجداول في `db_metadata.json`
- تقديم واجهة الويب المدمجة

### عُقد العمال (Worker Nodes)

#### العامل 1 — Go

| الجانب | التفاصيل |
|--------|----------|
| **اللغة** | Go 1.22 |
| **المنفذ** | 8081 |
| **قاعدة البيانات** | PostgreSQL على المنفذ 5432 |
| **المشغّل (Driver)** | `github.com/lib/pq` |
| **الملفات الأساسية** | `worker-go/main.go`, `worker-go/handlers.go`, `worker-go/db.go` |

#### العامل 2 — Go

| الجانب | التفاصيل |
|--------|----------|
| **اللغة** | Go 1.22 |
| **المنفذ** | 8082 |
| **قاعدة البيانات** | PostgreSQL على المنفذ 5433 |
| **المشغّل (Driver)** | `github.com/lib/pq` |

#### العامل 3 — Python

| الجانب | التفاصيل |
|--------|----------|
| **اللغة** | Python 3 |
| **الإطار** | FastAPI + uvicorn |
| **المنفذ** | 8085 |
| **قاعدة البيانات** | PostgreSQL على المنفذ 5434 |
| **المشغّل (Driver)** | `psycopg2-binary` |
| **الملفات الأساسية** | `worker-python/main.py`, `worker-python/db.py` |

**مسؤوليات العمال:**
- تنفيذ استعلامات SQL المستلمة من Master
- إدارة اتصالات قاعدة البيانات (Connection Pooling في Go، اتصالات مخبأة في Python)
- الرد بنتائج JSON
- توفير نقطة `/health` لمراقبة Master

### قواعد بيانات PostgreSQL

| قاعدة البيانات | الحاوية (Container) | المنفذ | العامل |
|----------------|---------------------|--------|--------|
| `db_node1` | `postgres-worker-1` | 5432 | العامل 1 (Go) |
| `db_node2` | `postgres-worker-2` | 5433 | العامل 2 (Go) |
| `db_node3` | `postgres-worker-3` | 5434 | العامل 3 (Python) |

كل عامل يتصل بنسخة PostgreSQL الخاصة به (أو حاوية Docker). يتم إنشاء قواعد البيانات ديناميكياً عبر أوامر `CREATE DATABASE`.

---

## الميزات الرئيسية

### تجزئة البيانات على مستوى الصفوف (FNV-32a)

يتم تعيين كل صف إلى عامل محدد بناءً على تجزئة قيمة **مفتاح التجزئة (Shard Key)**. يستخدم Master خوارزمية **FNV-32a**:

```
رقم_العامل = (FNV32a(قيمة_التجزئة) % عدد_العمال) + 1
```

هذا يضمن توجيهًا حتميًا — نفس قيمة التجزئة دائماً تُوجَّه لنفس العامل.

### النسخ الاحتياطي (Primary/Replica Replication)

كل عملية كتابة (INSERT, UPDATE, DELETE) تُرسَل إلى **عاملين** بشكل متزامن:
- **الأساسي (Primary)**: العامل المحدد بواسطة دالة التجزئة
- **النسخة (Replica)**: العامل التالي في الحلقة `(رقم_الأساسي % عدد_العمال) + 1`

إذا فشل كلاهما، تُرجع العملية خطأ. إذا نجح واحد، تُعلَّم النتيجة كـ `"partial"`.

### استعلامات Scatter-Gather

عندما لا يحتوي استعلام SELECT على **قيمة تجزئة**، يقوم Master ببث الاستعلام إلى **جميع العمال النشطين** بشكل متزامن باستخدام Goroutines، ويجمع النتائج عبر Channels، و**يزيل التكرار** (بتجاهل عمود `id` التلقائي)، ويدمجها في رد واحد.

### مراقبة الصحة (Health Monitoring)

يقوم Master بفحص نقطة `/health` لكل عامل **كل 5 ثوانٍ**. العمال المعطّلون يُعلَّمون كـ `IsAlive: false` ويتم تخطيهم أثناء التوجيه. عندما يتعافى العامل، يُعاد إضافته تلقائياً.

### حفظ البيانات الوصفية (Metadata Persistence)

بيانات قواعد البيانات والجداول الوصفية تُحفَظ في `master-go/db_metadata.json` مع حماية **Mutex** للقراءة/الكتابة. البيانات الوصفية تبقى بعد إعادة تشغيل Master وتُحمَّل عند البدء.

### الحماية من حقن SQL

يقوم Master بالتحقق من جميع المعرّفات (أسماء قواعد البيانات، أسماء الجداول، أسماء الأعمدة) ضد نمط regex صارم (`^[a-zA-Z_][a-zA-Z0-9_]*$`). الشروط تُتحقَّق ضد مجموعة أحرف مسموحة ويُفحَص وجود كلمات SQL محجوزة.

### واجهة الويب

تطبيق صفحة واحدة حديث بـ **ثيم داكن** مبني بـ **TailwindCSS**، يتضمن:
- لوحة معلومات بإحصائيات فورية
- إدارة قواعد البيانات (إنشاء، تسجيل، حذف)
- إدارة الجداول (إنشاء، حذف، عرض)
- عمليات البيانات (إدراج، تحديد، تحديث، حذف، ربط)
- مراقبة حالة النظام مع مؤشرات صحة العمال المباشرة

---

## هيكل المجلدات

```
distributed-db-project/
├── master-go/
│   ├── main.go              # نقطة دخول Master، خادم HTTP، واجهة مدمجة
│   ├── handlers.go          # جميع معالجات نقاط API (940 سطر)
│   ├── replication.go       # نسخ الاستعلامات للأساسي + النسخة
│   ├── router.go            # تجزئة FNV-32a، بحث العمال، رقم النسخة
│   ├── health.go            # مراقب الصحة (مؤقت كل 5 ثوانٍ)
│   ├── metadata.go          # مخزن البيانات الوصفية (حفظ JSON)
│   ├── config.go            # تعريفات العمال، التحقق من المدخلات
│   ├── db_metadata.json     # بيانات قواعد البيانات/الجداول المحفوظة
│   ├── go.mod               # تعريف وحدة Go
│   └── static/
│       └── index.html       # واجهة الويب (TailwindCSS، SPA)
│
├── worker-go/
│   ├── main.go              # نقطة دخول العامل، خادم HTTP
│   ├── handlers.go          # معالج تنفيذ الاستعلامات
│   ├── db.go                # تجمع اتصالات قاعدة البيانات، تنفيذ الاستعلامات
│   ├── go.mod               # وحدة Go (lib/pq)
│   └── go.sum               # checksums الاعتماديات
│
├── worker-python/
│   ├── main.py              # تطبيق FastAPI، نقاط /execute و /health
│   ├── db.py                # اتصالات قاعدة البيانات، تنفيذ الاستعلامات
│   ├── requirements.txt     # اعتماديات Python (fastapi, uvicorn, psycopg2)
│   └── run.sh               # غلاف Shell لتشغيل عامل Python
│
├── systemd/
│   ├── master-db.service    # وحدة Systemd لـ Master
│   ├── worker-db-1.service  # وحدة Systemd للعامل 1 (Go)
│   ├── worker-db-2.service  # وحدة Systemd للعامل 2 (Go)
│   └── worker-db-3.service  # وحدة Systemd للعامل 3 (Python)
│
├── bin/                     # الملفات الثنائية المترجمة (gitignored)
│   ├── master               # ملف Master الثنائي
│   └── worker               # ملف العامل الثنائي
│
├── Makefile                 # أوامر البناء والتشغيل والإدارة
├── setup.sh                 # سكريبت الإعداد التفاعلي
├── run-master-auto.sh       # غلاف إعادة تشغيل Master التلقائي
├── .env.example             # قالب إعدادات البيئة
├── .gitignore               # قواعد تجاهل Git
├── README.md                # التوثيق بالإنجليزية
├── READMEAR.md              # هذا الملف (التوثيق بالعربية)
└── test.txt                 # المتطلبات وملاحظات التصميم
```

---

## التقنيات المستخدمة

| المكون | التقنية |
|--------|---------|
| **العقدة المركزية** | Go 1.22, net/http, goroutines, channels, embed |
| **العاملان 1 و 2** | Go 1.22, net/http, database/sql, lib/pq |
| **العامل 3** | Python 3, FastAPI, uvicorn, psycopg2-binary |
| **قاعدة البيانات** | PostgreSQL (حاويات Docker) |
| **واجهة الويب** | HTML, JavaScript, TailwindCSS (CDN) |
| **إدارة العمليات** | Makefile, systemd, shell scripts |
| **خوارزمية التجزئة** | FNV-32a hash |

---

## المتطلبات المسبقة

- **Go 1.22+** — لبناء وتشغيل Master وعمال Go
- **Python 3.10+** — لتشغيل عامل Python
- **Docker** — لتشغيل حاويات PostgreSQL
- **Make** — لتشغيل أوامر البناء والإدارة
- **pip** — لتثبيت اعتماديات Python
- **أدوات عميل PostgreSQL** (اختياري) — للوصول المباشر لقاعدة البيانات

---

## التثبيت والإعداد

### 1. استنساخ المستودع

```bash
git clone <رابط-المستودع>
cd distributed-db-project
```

### 2. تشغيل حاويات PostgreSQL

```bash
docker run -d --name postgres-worker-1 \
  -e POSTGRES_PASSWORD=ahmed \
  -p 5432:5432 \
  postgres:latest

docker run -d --name postgres-worker-2 \
  -e POSTGRES_PASSWORD=ahmed \
  -p 5433:5432 \
  postgres:latest

docker run -d --name postgres-worker-3 \
  -e POSTGRES_PASSWORD=ahmed \
  -p 5434:5432 \
  postgres:latest
```

### 3. تشغيل سكريبت الإعداد

```bash
chmod +x setup.sh
./setup.sh
```

سكريبت الإعداد سيقوم بـ:
- التحقق من تثبيت Go و Python و Docker
- فحص حالة حاويات PostgreSQL
- إنشاء قواعد البيانات الأولية (`db_node1`, `db_node2`, `db_node3`)
- تثبيت اعتماديات Python
- بناء ملفات Go الثنائية
- تثبيت خدمات systemd للبدء التلقائي (اختياري)

### 4. الإعداد اليدوي (بديل)

```bash
# تثبيت اعتماديات Python
pip install -r worker-python/requirements.txt

# بناء الملفات الثنائية
make build
```

---

## تشغيل النظام

### الخيار 1: تشغيل جميع العقد (يدوي)

```bash
make run-all
```

يبدأ جميع العقد في المقدمة. اضغط `Ctrl+C` للإيقاف.

### الخيار 2: التشغيل مع إعادة التشغيل التلقائي (موصى به للتطوير)

```bash
make run-auto
```

- Master يعيد تشغيله تلقائياً خلال ثانيتين إذا تعطل
- العمال يبدأون كعمليات خلفية
- لاختبار إعادة التشغيل التلقائي: `pkill -9 -x master`

### الخيار 3: تشغيل عقد فردية

```bash
# Master فقط
make run-master

# العامل 1 (Go، منفذ قاعدة البيانات 5432)
make run-worker-1

# العامل 2 (Go، منفذ قاعدة البيانات 5433)
make run-worker-2

# العامل 3 (Python، منفذ قاعدة البيانات 5434)
make run-worker-3
```

### الخيار 4: خدمات Systemd (للإنتاج)

```bash
# تثبيت الخدمات
make install-service

# تمكين وتشغيل جميع الخدمات
make enable-service

# عرض السجلات
make logs-master
make logs-worker-1
make logs-worker-2
make logs-worker-3
```

### إيقاف النظام

```bash
make stop-all
```

يقتل جميع العمليات ويحرر جميع المنافذ (8080, 8081, 8082, 8085).

---

## مرجع واجهة البرمجة (API)

جميع النقاط تقبل طلبات **POST** بأجسام **JSON**. يعمل Master على `http://localhost:8080`.

### عمليات قاعدة البيانات

#### إنشاء قاعدة بيانات

```bash
curl -X POST http://localhost:8080/db/create \
  -H "Content-Type: application/json" \
  -d '{"db_name": "mydb"}'
```

**الرد:**
```json
{
  "status": "success",
  "db_name": "mydb"
}
```

#### تسجيل قاعدة بيانات موجودة

لقواعد البيانات الموجودة بالفعل في PostgreSQL لكنها غير متتبعة من Master:

```bash
curl -X POST http://localhost:8080/db/register \
  -H "Content-Type: application/json" \
  -d '{"db_name": "mydb"}'
```

#### حذف قاعدة بيانات

```bash
curl -X POST http://localhost:8080/db/drop \
  -H "Content-Type: application/json" \
  -d '{"db_name": "mydb"}'
```

يُنهي جميع الاتصالات النشطة قبل الحذف.

#### عرض قواعد البيانات

```bash
curl -X POST http://localhost:8080/db/list \
  -H "Content-Type: application/json" \
  -d '{}'
```

**الرد:**
```json
{
  "status": "success",
  "databases": [
    {
      "db_name": "mydb",
      "tables": ["users", "orders"]
    }
  ],
  "count": 1
}
```

### عمليات الجداول

#### إنشاء جدول

```bash
curl -X POST http://localhost:8080/table/create \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "columns": "id SERIAL PRIMARY KEY, user_id INT, name VARCHAR(50)",
    "shard_key": "user_id"
  }'
```

`shard_key` يحدد أي عمود يُستخدَم في حسابات التجزئة.

#### حذف جدول

```bash
curl -X POST http://localhost:8080/table/drop \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users"
  }'
```

### عمليات البيانات

#### إدراج (مع نسخ احتياطي)

```bash
curl -X POST http://localhost:8080/insert \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "data": {"user_id": 5, "name": "Ahmed"}
  }'
```

**الرد:**
```json
{
  "status": "success",
  "db_name": "mydb",
  "primary": "success",
  "replica": "success",
  "primary_worker": 2,
  "replica_worker": 3,
  "shard_value": 5,
  "primary_address": "http://localhost:8082",
  "replica_address": "http://localhost:8085"
}
```

#### تحديد (مستهدف — مع shard_value)

```bash
curl -X POST http://localhost:8080/select \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "shard_value": 5
  }'
```

يُوجَّه للعامل المحدد الذي يحمل هذه التجزئة. يعود لعامل النسخ إذا كان الأساسي معطلاً.

#### تحديد (Scatter-Gather — كل البيانات)

```bash
curl -X POST http://localhost:8080/select \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users"
  }'
```

يبث لجميع العمال النشطين، يزيل التكرار، ويدمج النتائج.

#### تحديد (مع شرط)

```bash
curl -X POST http://localhost:8080/select \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "condition": "name = '\''Ahmed'\''",
    "shard_value": 5
  }'
```

#### تحديث (مع نسخ احتياطي)

```bash
curl -X POST http://localhost:8080/update \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "data": {"name": "Ibrahem"},
    "condition": "user_id = 5",
    "shard_value": 5
  }'
```

**الرد:**
```json
{
  "status": "success",
  "db_name": "mydb",
  "primary": "success",
  "replica": "success",
  "primary_worker": 2,
  "replica_worker": 3,
  "primary_address": "http://localhost:8082",
  "replica_address": "http://localhost:8085"
}
```

#### حذف (مع نسخ احتياطي)

```bash
curl -X POST http://localhost:8080/delete \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "condition": "user_id = 5",
    "shard_value": 5
  }'
```

#### ربط الجداول (Join)

```bash
curl -X POST http://localhost:8080/join \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table1": "users",
    "table2": "orders",
    "join_on": "users.user_id = orders.user_id",
    "shard_value": 5
  }'
```

**الرد:**
```json
{
  "status": "success",
  "db_name": "mydb",
  "data": [
    {
      "id": 1,
      "user_id": 5,
      "name": "Ahmed",
      "product": "Laptop",
      "price": 1000
    }
  ],
  "worker": 2,
  "note": "Local Join - all data on same worker (Colocation)"
}
```

### عمليات النظام

#### عرض حالة النظام

```bash
curl -X POST http://localhost:8080/status \
  -H "Content-Type: application/json" \
  -d '{}'
```

**الرد:**
```json
{
  "databases": {
    "mydb": {
      "users": {"TableName": "users", "ShardKey": "user_id"},
      "orders": {"TableName": "orders", "ShardKey": "user_id"}
    }
  },
  "workers": [
    {"ID": 1, "Address": "http://localhost:8081", "IsAlive": true},
    {"ID": 2, "Address": "http://localhost:8082", "IsAlive": true},
    {"ID": 3, "Address": "http://localhost:8085", "IsAlive": true}
  ]
}
```

### نقاط العمال (داخلية — يستدعيها Master فقط)

| النقطة | الطريقة | الوصف |
|--------|---------|-------|
| `POST /execute` | POST | تنفيذ استعلام SQL (مصادقة عبر `X-Master-Token`) |
| `GET /health` | GET | فحص الصحة — يُرجع `{"status": "alive"}` أو 503 |

---

## منطق التجزئة والنسخ الاحتياطي

### خوارزمية التجزئة

```
┌──────────────┐     ┌──────────────┐     ┌──────────────┐
│ قيمة_التجزئة │────▶│  تجزئة       │────▶│ hash % 3 + 1 │────▶ رقم العامل
│ (مثال: 5)    │     │  FNV-32a     │     │              │     (1 أو 2 أو 3)
└──────────────┘     └──────────────┘     └──────────────┘
```

**أمثلة للتعيين:**

| قيمة_التجزئة | تجزئة (FNV-32a) | رقم العامل |
|-------------|----------------|-----------|
| 1 | 0x811C9DC5 | 2 |
| 5 | 0x... | يختلف |
| "Ahmed" | 0x... | يختلف |

العامل الدقيق يعتمد على مخرج التجزئة. الصيغة تضمن **توجيهًا حتميًا** — نفس القيمة دائماً تُوجَّه لنفس العامل.

### تعيين النسخة

```
العامل الأساسي → عامل النسخ
       1        →       2
       2        →       3
       3        →       1
```

الصيغة: `رقم_النسخة = (رقم_الأساسي % عدد_العمال) + 1`

هذا يخلق **طوبولوجيا حلقة** حيث ينسخ كل عامل للعامل التالي في التسلسل.

### تدفق الكتابة

```
                    ┌─────────────────────┐
                    │   Master يستلم      │
                    │   طلب INSERT        │
                    └──────────┬──────────┘
                               │
                    ┌──────────▼──────────┐
                    │  تجزئة shard_value  │
                    │  → الأساسي = 2      │
                    │  النسخة = 3         │
                    └──────────┬──────────┘
                               │
              ┌────────────────┼────────────────┐
              │                │                │
    ┌─────────▼─────┐  ┌──────▼───────┐        │
    │ Goroutine 1   │  │ Goroutine 2  │        │
    │ → العامل 2    │  │ → العامل 3   │        │
    │ (أساسي)       │  │ (نسخة)       │        │
    └─────────┬─────┘  └──────┬───────┘        │
              │                │                │
              ▼                ▼                │
    ┌─────────────────────────────────┐        │
    │    Channel (taggedResponse)     │        │
    └────────────────┬────────────────┘        │
                     │                         │
          ┌──────────▼──────────┐              │
          │  دمج الردود:        │              │
          │  - كلاهما نجح       │              │
          │  → "success"        │              │
          │  - واحد نجح         │              │
          │  → "partial"        │              │
          │  - كلاهما فشل       │              │
          │  → "error"          │              │
          └──────────┬──────────┘              │
                     │                         │
                     ▼                         │
              ┌──────────────┐                 │
              │   الرد       │                 │
              │   للعميل    │                 │
              └──────────────┘                 │
                                               │
```

### تدفق القراءة (مستهدف)

```
العميل ──▶ Master ──▶ تجزئة(shard_value) ──▶ العامل الأساسي
                                              │
                                    ┌─────────┴─────────┐
                                    │                   │
                              نجح؟                  فشل؟
                                    │                   │
                                    ▼                   ▼
                              إرجاع النتائج    جرّب عامل النسخ
                                                      │
                                              ┌───────┴───────┐
                                              │               │
                                          نجح؟              فشل؟
                                              │               │
                                              ▼               ▼
                                        إرجاع النتائج    إرجاع خطأ
```

### تدفق القراءة (Scatter-Gather)

```
العميل ──▶ Master
            │
    ┌───────┼───────┐
    │       │       │
    ▼       ▼       ▼
  W1      W2      W3   (goroutines متزامنة)
    │       │       │
    ▼       ▼       ▼
  ┌─┴───────┴───────┴─┐
  │   Channel         │
  │   (workerResult)  │
  └─────────┬─────────┘
            │
    ┌───────▼───────┐
    │ إزالة التكرار │
    │ (تجاهل id)    │
    └───────┬───────┘
            │
            ▼
      إرجاع النتائج
      المدمجة والمزالة
      التكرار للعميل
```

---

## الإعدادات

### متغيرات البيئة

| المتغير | القيمة الافتراضية | الوصف |
|---------|-------------------|-------|
| `MASTER_TOKEN` | `default-master-token` | رمز المصادقة للتواصل بين Master والعمال |
| `DB_PORT` | `5432` | منفذ PostgreSQL (لكل عامل) |
| `PORT` | `8085` | منفذ HTTP لعامل Python |

### ملف .env.example

```env
# إعدادات العقدة المركزية
MASTER_TOKEN=default-master-token

# إعدادات عُقد العمال
# العامل 1 (Go)
WORKER_1_PORT=8081
WORKER_1_DB_PORT=5432

# العامل 2 (Go)
WORKER_2_PORT=8082
WORKER_2_DB_PORT=5433

# العامل 3 (Python/FastAPI)
WORKER_3_PORT=8085
WORKER_3_DB_PORT=5434

# إعدادات PostgreSQL
PG_USER=postgres
PG_PASSWORD=ahmed
PG_HOST=localhost
PG_SSLMODE=disable
```

### إعدادات العمال (master-go/config.go)

```go
var Workers = []Worker{
    {ID: 1, Address: "http://localhost:8081", IsAlive: true},
    {ID: 2, Address: "http://localhost:8082", IsAlive: true},
    {ID: 3, Address: "http://localhost:8085", IsAlive: true},
}
```

لإضافة أو إزالة عمال، عدّل هذه القائمة وعدّل `numWorkers` accordingly.

---

## أوامر Makefile

| الأمر | الوصف |
|-------|-------|
| `make build` | بناء جميع الملفات الثنائية (master + worker) |
| `make build-master` | بناء ملف Master الثنائي فقط |
| `make build-workers` | بناء ملف العامل الثنائي فقط |
| `make run-all` | تشغيل جميع العقد يدوياً (مقدمة) |
| `make run-auto` | تشغيل جميع العقد مع إعادة تشغيل Master التلقائي |
| `make run-master` | تشغيل Master فقط |
| `make run-worker-1` | تشغيل العامل 1 (Go) |
| `make run-worker-2` | تشغيل العامل 2 (Go) |
| `make run-worker-3` | تشغيل العامل 3 (Python) |
| `make stop-all` | إيقاف جميع العقد وتحرير المنافذ |
| `make clean-ports` | قتل العمليات على المنافذ 8080-8085 |
| `make clean` | إزالة ملفات البناء |
| `make status` | فحص حالة النظام عبر API |
| `make install-service` | تثبيت وحدات خدمة systemd |
| `make enable-service` | تمكين وتشغيل جميع خدمات systemd |
| `make disable-service` | إيقاف وتعطيل جميع خدمات systemd |
| `make logs-master` | تتبع سجلات Master (journalctl) |
| `make logs-worker-1` | تتبع سجلات العامل 1 |
| `make logs-worker-2` | تتبع سجلات العامل 2 |
| `make logs-worker-3` | تتبع سجلات العامل 3 |

---

## خدمات Systemd

خدمات Systemd توفر إدارة عمليات **بمستوى الإنتاج** مع إعادة تشغيل تلقائية عند التعطل.

### الخدمات

| الخدمة | الوصف | الأمر/الملف الثنائي |
|--------|-------|---------------------|
| `master-db.service` | العقدة المركزية | `bin/master` |
| `worker-db-1.service` | العامل 1 (Go) | `bin/worker -port 8081` |
| `worker-db-2.service` | العامل 2 (Go) | `bin/worker -port 8082` |
| `worker-db-3.service` | العامل 3 (Python) | `python3 -m uvicorn main:app --port 8085` |

### جميع الخدمات مُعدّة بـ:

- `Restart=always` — إعادة تشغيل تلقائية عند أي فشل
- `RestartSec=2` — تأخير ثانيتين قبل إعادة التشغيل
- `StandardOutput=journal` — السجلات متاحة عبر `journalctl`

### إدارة الخدمات

```bash
# فحص الحالة
systemctl status master-db worker-db-1 worker-db-2 worker-db-3

# إعادة تشغيل خدمة واحدة
sudo systemctl restart master-db

# عرض السجلات
journalctl -u master-db -f
journalctl -u worker-db-3 -f
```

---

## واجهة الويب

النظام يتضمن **تطبيق ويب** مدمج يمكن الوصول إليه على `http://localhost:8080`.

### الميزات

- **لوحة المعلومات** — إحصائيات فورية (عدد قواعد البيانات، عدد الجداول، صحة العمال)
- **قواعد البيانات** — إنشاء، تسجيل، وحذف قواعد البيانات
- **الجداول** — إنشاء وحذف الجداول مع إعداد مفتاح التجزئة
- **البيانات** — عمليات الإدراج، التحديد، التحديث، الحذف، والربط مع وحدة استعلام
- **الحالة** — مراقبة صحة العمال المباشرة مع بطاقات الحالة ومخرج JSON كامل

### التقنيات

- **TailwindCSS** (CDN) للتنسيق
- **ثيم داكن** مع تأثيرات Glass-morphism
- تصميم **متجاوب** (شريط جانبي للموبايل، تخطيط سطح المكتب)
- **إشعارات Toast** لتعليق العمليات
- **نوافذ تأكيد** للعمليات التدميرية
- **تمييز صيغة JSON** في عرض الردود

---

## حل المشاكل

### المنافذ مشغولة بالفعل

```bash
make clean-ports
```

أو يدوياً:
```bash
fuser -k 8080/tcp 8081/tcp 8082/tcp 8085/tcp
```

### Master لا يبدأ

```bash
# تحقق من أن المنفذ فارغ
fuser 8080/tcp

# تحقق من السجلات (systemd)
journalctl -u master-db -n 50

# شغّل يدوياً لرؤية الأخطاء
make run-master
```

### عامل لا يستجيب

```bash
# فحص صحة العامل مباشرة
curl http://localhost:8081/health
curl http://localhost:8082/health
curl http://localhost:8085/health

# تحقق من اتصال PostgreSQL
docker ps | grep postgres

# تحقق من سجلات العامل
make logs-worker-1
```

### مشاكل عامل Python

```bash
# التحقق من الاعتماديات
pip install -r worker-python/requirements.txt

# اختبار يدوي
cd worker-python && python3 -m uvicorn main:app --host 0.0.0.0 --port 8085
```

### فشل اتصال قاعدة البيانات

```bash
# اختبار اتصال PostgreSQL
psql -h localhost -p 5432 -U postgres -c "SELECT 1"

# فحص حاويات Docker
docker ps -a | grep postgres

# تشغيل الحاويات المتوقفة
docker start postgres-worker-1 postgres-worker-2 postgres-worker-3
```

### تلف البيانات الوصفية

```bash
# إعادة تعيين البيانات الوصفية (تحذير: يفقد كل تتبع قواعد البيانات/الجداول)
rm master-go/db_metadata.json

# إعادة تشغيل Master لإنشاء ملف بيانات وصفية جديد
make stop-all && make run-auto
```

### Scatter-Gather يُرجع تكرارات

منطق إزالة التكرار يتجاهل عمود `id` عند مقارنة الصفوف. إذا رأيت تكرارات، تأكد أن جداولك لها عمود مفتاح أساسي ثابت باسم `id`.

---

## الترخيص

هذا المشروع مرخّص بموجب **رخصة MIT**.

```
MIT License

Copyright (c) 2026

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
