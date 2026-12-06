---
title: "Server Model Context Protocol (MCP)"
description: "Hubungkan asisten coding AI langsung ke dokumentasi, aturan arsitektur, dan spesifikasi komponen Krewire melalui protokol MCP."
tags:
  - mcp
  - ai
  - agents
  - ide
---

# Server Model Context Protocol (MCP)

Krewire menyediakan dukungan bawaan untuk **Model Context Protocol (MCP)** dari Anthropic melalui dua lingkungan berbeda yang saling melengkapi:

1. **Server MCP Pengembang Lokal (`krew mcp`)**: Terintegrasi langsung dalam driver CLI terpadu `krew`. Menginspeksi ruang kerja aktif, menjalankan gerbang mutu (quality gates), menghasilkan rekaman bukti verifikasi (`TaskVerificationRecord`), mengukur tolok ukur kinerja, dan memanggil pembuat scaffolding secara lokal melalui `stdio` atau HTTP/SSE lokal.
2. **Server MCP Publik Jarak Jauh (`https://krewire.com/mcp`)**: Dihosting secara global di portal resmi Krewire. Membekali asisten AI (Cursor, Claude Desktop, Antigravity, Windsurf) dengan kemampuan temu kembali leksikal berbatas-token atas dokumentasi resmi, katalog lengkap 66 komponen clean, modern `.kiw`, dan manifes Arsitektur Piramida 6 Lapisan dari 12 repositori resmi.

---

> **Satu endpoint**: `https://krewire.com/mcp` adalah satu-satunya URL yang Anda butuhkan. Endpoint ini menerima JSON-RPC melalui `POST` dan membuka aliran SSE melalui `GET` dengan `Accept: text/event-stream`. Rute lama `https://krewire.com/mcp/sse` dan `/mcp/message` tetap tersedia sebagai alias kompatibilitas mundur.

## 1. Panduan Koneksi Cepat

### A. Konfigurasi Cursor (`.cursor/mcp.json`)

Untuk menghubungkan Cursor ke server dokumentasi jarak jauh Krewire, tambahkan konfigurasi berikut pada `.cursor/mcp.json` di direktori utama proyek Anda:

```json
{
  "mcpServers": {
    "krewire": {
      "url": "https://krewire.com/mcp"
    }
  }
}
```

Atau untuk inspeksi proyek lokal secara luring menggunakan CLI `krew`:

```json
{
  "mcpServers": {
    "krewire-local": {
      "command": "krew",
      "args": ["mcp", "--stdio"]
    }
  }
}
```

### B. Konfigurasi Claude Desktop (`claude_desktop_config.json`)

Tambahkan Krewire ke berkas konfigurasi Claude Desktop:

- **macOS**: `~/Library/Application Support/Claude/claude_desktop_config.json`
- **Linux**: `~/.config/Claude/claude_desktop_config.json`
- **Windows**: `%APPDATA%\Claude\claude_desktop_config.json`

```json
{
  "mcpServers": {
    "krewire": {
      "url": "https://krewire.com/mcp"
    }
  }
}
```

---

## 2. Perkakas (Tools) MCP Jarak Jauh yang Tersedia

Saat asisten AI terhubung ke `https://krewire.com/mcp`, agen memperoleh akses ke 10 perkakas presisi tinggi berikut. Seluruh perkakas mengembalikan teks ringkas dalam `content` dan objek bertipe kuat dalam `structuredContent`:

- `search_docs(query, locale, limit)`: Pencarian teks lengkap leksikal berbobot TF-IDF di seluruh panduan dokumentasi Krewire. Mengembalikan kutipan berbatas-token (maksimal 200 rune) tanpa menyertakan seluruh badan markdown untuk menghemat konteks LLM.
- `get_doc(path, locale)`: Mengambil konten markdown lengkap beserta metadata dari bab dokumentasi resmi mana pun.
- `list_docs(locale)`: Menampilkan daftar hierarkis daftar isi dokumentasi dan metadata bab tanpa menyertakan seluruh badan markdown.
- `list_components(category)`: Menampilkan katalog lengkap 66 komponen UI clean, modern `.kiw` beserta kategori, deskripsi, dan varian gayanya.
- `get_component(name)`: Menampilkan spesifikasi properti lengkap, nilai asali, dependensi, pratinjau, dan templat markup `.kiw` mentah.
- `get_ecosystem()`: Menampilkan rincian resmi 12 repositori ekosistem, klasifikasi layer (Layer 0 hingga Layer 5), tata letak paket, dan metadata manifes berversi.
- `get_architecture_rules()`: Menyediakan aturan Arsitektur Piramida 6 Lapisan yang tidak dapat diubah, Tiga Pilar (3S), pengaman SafePath, dan invarian pure-Go.
- `check_layering_rule(from, to)`: Memvalidasi apakah usulan impor atau koneksi lateral mematuhi aturan Arsitektur Piramida 6 Lapisan.
- `generate_migration(table_name, migration_name)`: Membuat templat migrasi basis data Go code-first bergaya Laravel untuk `orm/migrate`.
- `scaffold_project_config(template, name)`: Menghasilkan konfigurasi deklaratif konvensi *zero-configuration* standar untuk beban kerja yang didukung.
- `get_cli_commands()`: Mengambil kamus perintah CLI pengembang resmi dan opsi penggunaan untuk `krew`.

---

## 3. Sumber Daya (Resources) & Perintah (Prompts)

### Resources
- `krewire://docs/toc`: Daftar isi lengkap naskah dokumentasi.
- `krewire://ecosystem`: Manifes 12 repositori resmi, batasan kepemilikan arsitektur, dan metadata provenansi.
- `krewire://components`: Spesifikasi komprehensif dan markup 66 komponen clean, modern `.kiw`.
- `krewire://architecture-rules` (alias `krewire://rules`): Filter arsitektur ketat, pengaman SafePath, dan batasan invarian pure-Go.

### Prompts
- `krewire-architect`: Memandu agen dalam merancang aplikasi di dalam Piramida 6 Lapisan Krewire.
- `kiw-component-builder`: Mengarahkan agen dalam menulis komponen `.kiw` modern yang aksesibel.
- `krewire-migrator`: Menjelaskan cara menulis migrasi basis data Go bergaya Laravel menggunakan `schema.Table`.
