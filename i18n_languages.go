package main

// i18n_languages.go — multi-language UI chrome beyond the original zh/en
// pair. The source language is Chinese; each language gets translations for a
// CORE set of high-frequency strings (tabs, toolbar actions, common dialog
// buttons and status words). Longer domain strings keep the existing English
// text and fall back to Chinese when nothing is available — tr() never
// blanks a label, so an incomplete language is never worse than readable.
//
// Honesty: these are human-conventional UI terms for each language, but the
// coverage is CORE, not 100%. The language picker labels each language by its
// own name; a language with only core coverage is marked with a "*" so the
// user is not misled into expecting a complete translation. See
// docs/dbeaver-ce-gap-analysis.md for the exact coverage claim.

import "strings"

// languageSpec declares a selectable language and whether it has full
// (>=90% of the chrome) or core-only coverage.
type languageSpec struct {
	Code, Label string
	CoreOnly    bool
}

// coreLanguages extends the original zh/en pair to 25 selectable languages.
// en and zh have full dictionaries; the rest are core-coverage (see header).
var coreLanguages = []languageSpec{
	{"zh", "中文", false},
	{"en", "English", false},
	{"ja", "日本語", true},
	{"ko", "한국어", true},
	{"fr", "Français", true},
	{"de", "Deutsch", true},
	{"es", "Español", true},
	{"it", "Italiano", true},
	{"pt", "Português", true},
	{"ru", "Русский", true},
	{"zh-TW", "繁體中文", true},
	{"nl", "Nederlands", true},
	{"sv", "Svenska", true},
	{"pl", "Polski", true},
	{"tr", "Türkçe", true},
	{"ar", "العربية", true},
	{"hi", "हिन्दी", true},
	{"th", "ไทย", true},
	{"vi", "Tiếng Việt", true},
	{"id", "Bahasa Indonesia", true},
	{"ms", "Bahasa Melayu", true},
	{"cs", "Čeština", true},
	{"el", "Ελληνικά", true},
	{"he", "עברית", true},
	{"ro", "Română", true},
}

// coreTranslations maps a Chinese source string to its translation in every
// core language code. Only high-frequency chrome words belong here; domain
// strings (SQL, engine names, driver errors) stay verbatim. The table is
// intentionally kept separate from the long-tail `translations` so a core
// word is translated in all 24 languages without inflating the 560-key map.
var coreTranslations = map[string]map[string]string{
	// tab strip
	"数据": ja("データ", "데이터", "Données", "Daten", "Datos", "Dati", "Dados", "Данные", "資料", "Gegevens", "Data", "Dane", "Veri", "البيانات", "डेटा", "ข้อมูล", "Dữ liệu", "Data", "Data", "Data", "Δεδομένα", "נתונים", "Date"),
	"结构": ja("構造", "구조", "Structure", "Struktur", "Estructura", "Struttura", "Estrutura", "Структура", "結構", "Structuur", "Struktur", "Struktura", "Yapı", "الهيكل", "संरचना", "โครงสร้าง", "Cấu trúc", "Struktur", "Struktur", "Struktura", "Δομή", "מבנה", "Structură"),
	"计划": ja("実行計画", "실행 계획", "Plan", "Plan", "Plan", "Piano", "Plano", "План", "執行計畫", "Plan", "Plan", "Plan", "Plan", "الخطة", "योजना", "แผน", "Kế hoạch", "Rencana", "Pelan", "Plán", "Πλάνο", "תוכנית", "Plan"),
	"搜索": ja("検索", "검색", "Recherche", "Suche", "Buscar", "Cerca", "Buscar", "Поиск", "搜尋", "Zoeken", "Sök", "Szukaj", "Ara", "بحث", "खोज", "ค้นหา", "Tìm kiếm", "Cari", "Cari", "Hledat", "Αναζήτηση", "חיפוש", "Căutare"),
	"脚本": ja("スクリプト", "스크립트", "Scripts", "Skripte", "Scripts", "Script", "Scripts", "Скрипты", "指令碼", "Scripts", "Skript", "Skrypty", "Betikler", "النصوص", "स्क्रिप्ट", "สคริปต์", "Tập lệnh", "Skrip", "Skrip", "Skripty", "Σενάρια", "תסריטים", "Scripturi"),
	"对比": ja("比較", "비교", "Comparer", "Vergleich", "Comparar", "Confronta", "Comparar", "Сравнение", "比較", "Vergelijken", "Jämför", "Porównaj", "Karşılaştır", "مقارنة", "तुलना", "เปรียบเทียบ", "So sánh", "Bandingkan", "Banding", "Porovnat", "Σύγκριση", "השוואה", "Comparare"),
	"历史": ja("履歴", "기록", "Historique", "Verlauf", "Historial", "Cronologia", "Histórico", "История", "歷程", "Geschiedenis", "Historik", "Historia", "Geçmiş", "السجل", "इतिहास", "ประวัติ", "Lịch sử", "Riwayat", "Sejarah", "Historie", "Ιστορικό", "היסטוריה", "Istorie"),
	"关于": ja("バージョン情報", "정보", "À propos", "Über", "Acerca de", "Informazioni", "Sobre", "О программе", "關於", "Over", "Om", "Informacje", "Hakkında", "حول", "परिचय", "เกี่ยวกับ", "Giới thiệu", "Tentang", "Perihal", "O aplikaci", "Σχετικά", "אודות", "Despre"),
	// toolbar / common actions
	"连接…":   ja("接続…", "연결…", "Connecter…", "Verbinden…", "Conectar…", "Connetti…", "Conectar…", "Подключить…", "連線…", "Verbinden…", "Anslut…", "Połącz…", "Bağlan…", "اتصال…", "कनेक्ट करें…", "เชื่อมต่อ…", "Kết nối…", "Hubungkan…", "Sambung…", "Připojit…", "Σύνδεση…", "חיבור…", "Conectare…"),
	"断开":    ja("切断", "연결 해제", "Déconnecter", "Trennen", "Desconectar", "Disconnetti", "Desconectar", "Отключить", "中斷連線", "Verbreken", "Koppla från", "Rozłącz", "Bağlantıyı kes", "قطع الاتصال", "डिस्कनेक्ट", "ตัดการเชื่อมต่อ", "Ngắt kết nối", "Putuskan", "Putus", "Odpojit", "Αποσύνδεση", "ניתוק", "Deconectare"),
	"运行":    ja("実行", "실행", "Exécuter", "Ausführen", "Ejecutar", "Esegui", "Executar", "Выполнить", "執行", "Uitvoeren", "Kör", "Uruchom", "Çalıştır", "تشغيل", "चलाएँ", "รัน", "Chạy", "Jalankan", "Laksana", "Spustit", "Εκτέλεση", "הרץ", "Rulează"),
	"停止":    ja("停止", "중지", "Arrêter", "Stopp", "Detener", "Ferma", "Parar", "Остановить", "停止", "Stoppen", "Stoppa", "Zatrzymaj", "Durdur", "إيقاف", "रोकें", "หยุด", "Dừng", "Hentikan", "Berhenti", "Zastavit", "Διακοπή", "עצור", "Oprește"),
	"复制":    ja("コピー", "복사", "Copier", "Kopieren", "Copiar", "Copia", "Copiar", "Копировать", "複製", "Kopiëren", "Kopiera", "Kopiuj", "Kopyala", "نسخ", "कॉपी", "คัดลอก", "Sao chép", "Salin", "Salin", "Kopírovat", "Αντιγραφή", "העתק", "Copiază"),
	"导出":    ja("エクスポート", "내보내기", "Exporter", "Exportieren", "Exportar", "Esporta", "Exportar", "Экспорт", "匯出", "Exporteren", "Exportera", "Eksportuj", "Dışa aktar", "تصدير", "निर्यात", "ส่งออก", "Xuất", "Ekspor", "Eksport", "Exportovat", "Εξαγωγή", "ייצוא", "Exportă"),
	"格式化":   ja("フォーマット", "서식", "Formater", "Formatieren", "Formatear", "Formatta", "Formatar", "Форматировать", "格式化", "Formatteren", "Formatera", "Formatuj", "Biçimlendir", "تنسيق", "फ़ॉर्मैट", "จัดรูปแบบ", "Định dạng", "Format", "Format", "Formátovat", "Μορφοποίηση", "עיצוב", "Formatează"),
	"取消":    ja("キャンセル", "취소", "Annuler", "Abbrechen", "Cancelar", "Annulla", "Cancelar", "Отмена", "取消", "Annuleren", "Avbryt", "Anuluj", "İptal", "إلغاء", "रद्द करें", "ยกเลิก", "Hủy", "Batal", "Batal", "Zrušit", "Ακύρωση", "ביטול", "Anulează"),
	"关闭":    ja("閉じる", "닫기", "Fermer", "Schließen", "Cerrar", "Chiudi", "Fechar", "Закрыть", "關閉", "Sluiten", "Stäng", "Zamknij", "Kapat", "إغلاق", "बंद करें", "ปิด", "Đóng", "Tutup", "Tutup", "Zavřít", "Κλείσιμο", "סגור", "Închide"),
	"删除":    ja("削除", "삭제", "Supprimer", "Löschen", "Eliminar", "Elimina", "Excluir", "Удалить", "刪除", "Verwijderen", "Ta bort", "Usuń", "Sil", "حذف", "हटाएँ", "ลบ", "Xóa", "Hapus", "Padam", "Smazat", "Διαγραφή", "מחק", "Șterge"),
	"刷新":    ja("更新", "새로고침", "Actualiser", "Aktualisieren", "Actualizar", "Aggiorna", "Atualizar", "Обновить", "重新整理", "Vernieuwen", "Uppdatera", "Odśwież", "Yenile", "تحديث", "रिफ्रेश", "รีเฟรช", "Làm mới", "Muat semula", "Segar semula", "Obnovit", "Ανανέωση", "רענן", "Reîmprospătează"),
	"保存":    ja("保存", "저장", "Enregistrer", "Speichern", "Guardar", "Salva", "Salvar", "Сохранить", "儲存", "Opslaan", "Spara", "Zapisz", "Kaydet", "حفظ", "सहेजें", "บันทึก", "Lưu", "Simpan", "Simpan", "Uložit", "Αποθήκευση", "שמור", "Salvează"),
	"确定":    ja("OK", "확인", "OK", "OK", "Aceptar", "OK", "OK", "ОК", "確定", "OK", "OK", "OK", "Tamam", "موافق", "ठीक", "ตกลง", "OK", "OK", "OK", "OK", "OK", "אישור", "OK"),
	"新建":    ja("新規", "새로 만들기", "Nouveau", "Neu", "Nuevo", "Nuovo", "Novo", "Создать", "新增", "Nieuw", "Ny", "Nowy", "Yeni", "جديد", "नया", "ใหม่", "Mới", "Baru", "Baharu", "Nový", "Νέο", "חדש", "Nou"),
	"语言":    ja("言語", "언어", "Langue", "Sprache", "Idioma", "Lingua", "Idioma", "Язык", "語言", "Taal", "Språk", "Język", "Dil", "اللغة", "भाषा", "ภาษา", "Ngôn ngữ", "Bahasa", "Bahasa", "Jazyk", "Γλώσσα", "שפה", "Limbă"),
	"主题":    ja("テーマ", "테마", "Thème", "Design", "Tema", "Tema", "Tema", "Тема", "主題", "Thema", "Tema", "Motyw", "Tema", "المظهر", "थीम", "ธีม", "Chủ đề", "Tema", "Tema", "Téma", "Θέμα", "ערכת נושא", "Temă"),
	"连接":    ja("接続", "연결", "Connexions", "Verbindungen", "Conexiones", "Connessioni", "Conexões", "Подключения", "連線", "Verbindingen", "Anslutningar", "Połączenia", "Bağlantılar", "اتصالات", "कनेक्शन", "การเชื่อมต่อ", "Kết nối", "Koneksi", "Sambungan", "Připojení", "Συνδέσεις", "חיבורים", "Conectări"),
	"结果":    ja("結果", "결과", "Résultats", "Ergebnisse", "Resultados", "Risultati", "Resultados", "Результаты", "結果", "Resultaten", "Resultat", "Wyniki", "Sonuçlar", "النتائج", "परिणाम", "ผลลัพธ์", "Kết quả", "Hasil", "Hasil", "Výsledky", "Αποτελέσματα", "תוצאות", "Rezultate"),
	"密码":    ja("パスワード", "비밀번호", "Mot de passe", "Passwort", "Contraseña", "Password", "Senha", "Пароль", "密碼", "Wachtwoord", "Lösenord", "Hasło", "Şifre", "كلمة المرور", "पासवर्ड", "รหัสผ่าน", "Mật khẩu", "Kata sandi", "Kata laluan", "Heslo", "Κωδικός", "סיסמה", "Parolă"),
	"用户":    ja("ユーザー", "사용자", "Utilisateur", "Benutzer", "Usuario", "Utente", "Usuário", "Пользователь", "使用者", "Gebruiker", "Användare", "Użytkownik", "Kullanıcı", "المستخدم", "उपयोगकर्ता", "ผู้ใช้", "Người dùng", "Pengguna", "Pengguna", "Uživatel", "Χρήστης", "משתמש", "Utilizator"),
	"数据库":   ja("データベース", "데이터베이스", "Base de données", "Datenbank", "Base de datos", "Database", "Banco de dados", "База данных", "資料庫", "Databank", "Databas", "Baza danych", "Veritabanı", "قاعدة البيانات", "डेटाबेस", "ฐานข้อมูล", "Cơ sở dữ liệu", "Basis data", "Pangkalan data", "Databáze", "Βάση δεδομένων", "מסד נתונים", "Bază de date"),
	"表":     ja("テーブル", "테이블", "Table", "Tabelle", "Tabla", "Tabella", "Tabela", "Таблица", "資料表", "Tabel", "Tabell", "Tabela", "Tablo", "جدول", "तालिका", "ตาราง", "Bảng", "Tabel", "Jadual", "Tabulka", "Πίνακας", "טבלה", "Tabel"),
	"索引":    ja("インデックス", "인덱스", "Index", "Index", "Índice", "Indice", "Índice", "Индекс", "索引", "Index", "Index", "Indeks", "Dizin", "فهرس", "सूचकांक", "ดัชนี", "Chỉ mục", "Indeks", "Indeks", "Index", "Δείκτης", "אינדקס", "Index"),
	"外键":    ja("外部キー", "외래 키", "Clé étrangère", "Fremdschlüssel", "Clave foránea", "Chiave esterna", "Chave estrangeira", "Внешний ключ", "外部索引鍵", "Vreemde sleutel", "Främmande nyckel", "Klucz obcy", "Yabancı anahtar", "مفتاح خارجي", "विदेशी कुंजी", "คีย์ต่างประเทศ", "Khóa ngoại", "Kunci asing", "Kunci asing", "Cizí klíč", "Ξένο κλειδί", "מפתח זר", "Cheie externă"),
	"视图":    ja("ビュー", "뷰", "Vue", "Ansicht", "Vista", "Vista", "Visão", "Представление", "檢視表", "Weergave", "Vy", "Widok", "Görünüm", "عرض", "दृश्य", "มุมมอง", "Khung nhìn", "Tampilan", "Paparan", "Pohled", "Προβολή", "תצוגה", "Vizualizare"),
	"序列":    ja("シーケンス", "시퀀스", "Séquence", "Sequenz", "Secuencia", "Sequenza", "Sequência", "Последовательность", "序列", "Sequentie", "Sekvens", "Sekwencja", "Dizi", "تسلسل", "अनुक्रम", "ลำดับ", "Chuỗi", "Sekuens", "Jujukan", "Sekvence", "Ακολουθία", "רצף", "Secvență"),
	"触发器":   ja("トリガー", "트리거", "Déclencheur", "Trigger", "Disparador", "Trigger", "Gatilho", "Триггер", "觸發程序", "Trigger", "Trigger", "Wyzwalacz", "Tetikleyici", "محفز", "ट्रिगर", "ทริกเกอร์", "Kích hoạt", "Pemicu", "Pencetus", "Spouštěč", "Ενεργοποιητής", "טריגר", "Declanșator"),
	"执行":    ja("実行", "실행", "Exécuter", "Ausführen", "Ejecutar", "Esegui", "Executar", "Выполнить", "執行", "Uitvoeren", "Kör", "Wykonaj", "Çalıştır", "تنفيذ", "निष्पादित", "ดำเนินการ", "Thực thi", "Jalankan", "Laksana", "Spustit", "Εκτέλεση", "בצע", "Rulează"),
	"应用":    ja("適用", "적용", "Appliquer", "Anwenden", "Aplicar", "Applica", "Aplicar", "Применить", "套用", "Toepassen", "Tillämpa", "Zastosuj", "Uygula", "تطبيق", "लागू करें", "ใช้", "Áp dụng", "Terapkan", "Guna", "Použít", "Εφαρμογή", "החל", "Aplică"),
	"添加":    ja("追加", "추가", "Ajouter", "Hinzufügen", "Añadir", "Aggiungi", "Adicionar", "Добавить", "新增", "Toevoegen", "Lägg till", "Dodaj", "Ekle", "إضافة", "जोड़ें", "เพิ่ม", "Thêm", "Tambah", "Tambah", "Přidat", "Προσθήκη", "הוסף", "Adaugă"),
	"确认执行":  ja("実行の確認", "실행 확인", "Confirmer l'exécution", "Ausführung bestätigen", "Confirmar ejecución", "Conferma esecuzione", "Confirmar execução", "Подтвердить выполнение", "確認執行", "Uitvoering bevestigen", "Bekräfta körning", "Potwierdź wykonanie", "Yürütmeyi onayla", "تأكيد التنفيذ", "निष्पादन की पुष्टि", "ยืนยันการรัน", "Xác nhận thực thi", "Konfirmasi jalankan", "Sahkan laksana", "Potvrdit spuštění", "Επιβεβαίωση εκτέλεσης", "אישור ביצוע", "Confirmă execuția"),
	"正在执行…": ja("実行中…", "실행 중…", "Exécution…", "Wird ausgeführt…", "Ejecutando…", "Esecuzione…", "Executando…", "Выполнение…", "執行中…", "Uitvoeren…", "Kör…", "Wykonywanie…", "Çalıştırılıyor…", "جارٍ التنفيذ…", "चल रहा है…", "กำลังรัน…", "Đang thực thi…", "Menjalankan…", "Sedang laksana…", "Spouští se…", "Εκτέλεση…", "מתבצע…", "Se execută…"),
	"完成":    ja("完了", "완료", "Terminé", "Fertig", "Completado", "Completato", "Concluído", "Готово", "完成", "Voltooid", "Klart", "Gotowe", "Tamamlandı", "اكتمل", "पूर्ण", "เสร็จแล้ว", "Hoàn tất", "Selesai", "Siap", "Hotovo", "Ολοκληρώθηκε", "הושלם", "Finalizat"),
	"失败":    ja("失敗", "실패", "Échec", "Fehlgeschlagen", "Error", "Errore", "Falha", "Ошибка", "失敗", "Mislukt", "Misslyckades", "Niepowodzenie", "Başarısız", "فشل", "विफल", "ล้มเหลว", "Thất bại", "Gagal", "Gagal", "Selhalo", "Αποτυχία", "נכשל", "Eșec"),
	"无":     ja("なし", "없음", "Aucun", "Keine", "Ninguno", "Nessuno", "Nenhum", "Нет", "無", "Geen", "Ingen", "Brak", "Yok", "لا يوجد", "कोई नहीं", "ไม่มี", "Không", "Tidak ada", "Tiada", "Žádné", "Κανένα", "אין", "Niciun"),
}

// ja builds a core translation row from the 23 non-zh/non-en languages in a
// fixed order. English is supplied by the full dictionary, so it is not
// repeated here; zh is the source text.
// Order: ja, ko, fr, de, es, it, pt, ru, zh-TW, nl, sv, pl, tr, ar, hi,
// th, vi, id, ms, cs, el, he, ro.
func ja(jp, ko, fr, de, es, it, pt, ru, tw, nl, sv, pl, tr, ar, hi, th, vi, idID, ms, cs, el, he, ro string) map[string]string {
	return map[string]string{
		"ja": jp, "ko": ko, "fr": fr, "de": de, "es": es, "it": it, "pt": pt, "ru": ru,
		"zh-TW": tw, "nl": nl, "sv": sv, "pl": pl, "tr": tr, "ar": ar, "hi": hi, "th": th,
		"vi": vi, "id": idID, "ms": ms, "cs": cs, "el": el, "he": he, "ro": ro,
	}
}

// coreTranslationFor returns a core-language translation for a source string,
// or "" if the string is not in the core table (then the caller falls back to
// the full dictionary / Chinese).
func coreTranslationFor(source, code string) string {
	if row, ok := coreTranslations[source]; ok {
		return strings.TrimSpace(row[code])
	}
	return ""
}

// languageHasCoreOnly reports whether a language is marked as partial.
func languageHasCoreOnly(code string) bool {
	for _, l := range coreLanguages {
		if l.Code == code {
			return l.CoreOnly
		}
	}
	return false
}
