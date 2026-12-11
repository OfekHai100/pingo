from docx import Document
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.section import WD_SECTION
from docx.shared import Pt, RGBColor, Inches
from docx.oxml import OxmlElement
from docx.oxml.ns import qn

OUT = "README-OFFLINE-he.docx"

def rtl(paragraph):
    paragraph.alignment = WD_ALIGN_PARAGRAPH.RIGHT
    ppr = paragraph._p.get_or_add_pPr()
    bidi = ppr.find(qn('w:bidi'))
    if bidi is None:
        bidi = OxmlElement('w:bidi')
        ppr.append(bidi)
    bidi.set(qn('w:val'), '1')

def set_cell_shading(cell, fill):
    tcpr = cell._tc.get_or_add_tcPr()
    shd = OxmlElement('w:shd')
    shd.set(qn('w:fill'), fill)
    tcpr.append(shd)

def add_heading(doc, text, level=1):
    p = doc.add_paragraph(style=f'Heading {level}')
    rtl(p)
    p.paragraph_format.space_before = Pt(12 if level == 1 else 8)
    p.paragraph_format.space_after = Pt(5)
    r = p.add_run(text)
    r.font.name = 'Arial'
    r.font.color.rgb = RGBColor(0, 0, 0)
    return p

def add_body(doc, text, bold_prefix=None):
    p = doc.add_paragraph(style='Body Text')
    rtl(p)
    p.paragraph_format.space_after = Pt(6)
    p.paragraph_format.line_spacing = 1.15
    if bold_prefix and text.startswith(bold_prefix):
        p.add_run(bold_prefix).bold = True
        p.add_run(text[len(bold_prefix):])
    else:
        p.add_run(text)
    for r in p.runs:
        r.font.name = 'Arial'
        r.font.size = Pt(11)
    return p

def add_bullet(doc, text):
    # Use a literal bullet instead of Word's List Bullet style. The built-in
    # list style places the marker on the wrong side in some RTL renderers.
    p = doc.add_paragraph()
    rtl(p)
    p.paragraph_format.right_indent = Inches(0.2)
    p.paragraph_format.first_line_indent = Inches(-0.2)
    p.paragraph_format.space_after = Pt(3)
    p.add_run('• ' + text)
    for r in p.runs:
        r.font.name = 'Arial'
        r.font.size = Pt(11)
    return p

def add_code(doc, text):
    p = doc.add_paragraph()
    p.alignment = WD_ALIGN_PARAGRAPH.LEFT
    p.paragraph_format.left_indent = Inches(0.25)
    p.paragraph_format.space_after = Pt(3)
    r = p.add_run(text)
    r.font.name = 'Consolas'
    r.font.size = Pt(10)
    return p

doc = Document()
# Tell Word that the document's bidirectional language is Hebrew. This helps
# Word and other renderers choose Hebrew shaping and punctuation behavior.
settings = doc.settings.element
theme_lang = settings.find(qn('w:themeFontLang'))
if theme_lang is None:
    theme_lang = OxmlElement('w:themeFontLang')
    settings.append(theme_lang)
theme_lang.set(qn('w:bidi'), 'he-IL')
sec = doc.sections[0]
sec.top_margin = Inches(0.65)
sec.bottom_margin = Inches(0.65)
sec.left_margin = Inches(0.8)
sec.right_margin = Inches(0.8)

styles = doc.styles
styles['Normal'].font.name = 'Arial'
styles['Normal'].font.size = Pt(11)
styles['Title'].font.name = 'Arial'
styles['Title'].font.size = Pt(24)
styles['Title'].font.bold = True
styles['Title'].font.color.rgb = RGBColor(31, 78, 121)
for level, size in [(1, 15), (2, 12)]:
    st = styles[f'Heading {level}']
    st.font.name = 'Arial'
    st.font.size = Pt(size)
    st.font.bold = True
    st.font.color.rgb = RGBColor(31, 78, 121)

p = doc.add_paragraph(style='Title')
rtl(p)
p.add_run('פינגו - מדריך התקנה למשתמשים')
p.paragraph_format.space_after = Pt(4)

p = doc.add_paragraph()
rtl(p)
p.paragraph_format.space_after = Pt(12)
r = p.add_run('מדריך קצר וברור להתקנת פינגו ב-Windows')
r.font.name = 'Arial'; r.font.size = Pt(12); r.font.color.rgb = RGBColor(89, 89, 89)

add_body(doc, 'המסמך הזה מסביר איך להתקין ולהפעיל את פינגו. לא צריך ידע טכני, ולא צריך חיבור לאינטרנט בזמן ההתקנה.')

add_heading(doc, 'מה מקבלים', 1)
add_body(doc, 'פינגו מציג את מצב התקינות והזמינות של התקנים ברשת. אפשר להוסיף התקנים לפי כתובת IP, שם מחשב או דומיין, וגם להדביק כתובת URL. גם האפשרות "ייבוא מהפינגווין" תומכת באותם סוגי כתובות.')

add_heading(doc, 'לפני שמתחילים', 1)
for t in ['מערכת Windows 64-bit.', 'לפחות כמה ג׳יגה-בייט פנויים בכונן. הקובץ דחוס, וההתקנה מחלצת רכיבים נוספים.', 'מחלצים את כל קובץ ה-ZIP לתיקייה רגילה לפני ההפעלה. לא מפעילים את ההתקנה מתוך חלון ה-ZIP, ולא מפרידים את Pingo Setup.exe מתיקיית payload.']:
    add_bullet(doc, t)

add_heading(doc, 'התקנה רגילה', 1)
for t in ['פותחים את קובץ ה-ZIP ובוחרים "חלץ הכול".', 'נכנסים לתיקייה שנוצרה ומפעילים בלחיצה כפולה את Pingo Setup.exe.', 'בוחרים Install.', 'בוחרים Full כדי לקבל את כל לוחות הבקרה והמדדים. בוחרים Minimal רק אם רוצים התקנה מצומצמת.', 'משאירים את תיקיות ההתקנה והנתונים כפי שהן, אלא אם יש סיבה לשנות אותן.', 'קובעים שם משתמש וסיסמת מנהל ושומרים אותם במקום בטוח.', 'לוחצים Install וממתינים עד שמופיעה הודעה שההתקנה הסתיימה.', 'פותחים בדפדפן את http://127.0.0.1:8080 ומתחברים עם פרטי המנהל.']:
    add_bullet(doc, t)

add_heading(doc, 'כתובות של התקנים', 1)
add_body(doc, 'בשדה כתובת היעד אפשר לכתוב כתובת IP, שם מחשב, דומיין או URL:')
for t in ['192.168.1.20', 'router.home', 'https://router.example.com/status', 'tng.topsecret']:
    add_code(doc, t)
add_body(doc, 'אם שם המארח או ה-URL אינם נפתרים ב-DNS, השמירה והייבוא עדיין מסתיימים ללא שגיאה, וההתקן מוצג במצב DOWN. ב-URL נלקח שם המארח בלבד; הנתיב והפורט אינם משמשים לבדיקת ה-ping.')

add_heading(doc, 'אחרי ההתקנה', 1)
for t in ['פינגו מופעל אוטומטית בכניסה ל-Windows.', 'כדי לעצור או להפעיל מחדש משתמשים בכפתורי ההפעלה בתוכנת ההתקנה.', 'בהסרה רגילה הנתונים נשמרים, כדי שאפשר יהיה להתקין מחדש. מחיקה מלאה של הנתונים היא פעולה נפרדת ומכוונת.']:
    add_bullet(doc, t)

add_heading(doc, 'אם משהו לא עובד', 1)
for t in ['הודעה על payload חסר: ודאו שאתם מפעילים את ההתקנה מתוך התיקייה שחולצה, ושקיימת לידה תיקיית payload.', 'הדפדפן לא נפתח: המתינו דקה ורעננו את http://127.0.0.1:8080.', 'פורט 8080 כבר בשימוש: פנו למנהל המערכת או השתמשו בהתקנה המתקדמת עם פורט אחר.', 'לקבלת מידע טכני, הפעילו את pinger-setup.exe diagnose. קובץ האבחון נשמר בתיקיית הנתונים.']:
    add_bullet(doc, t)

add_heading(doc, 'התקנה מתקדמת', 1)
add_body(doc, 'למנהל מערכת אפשר לפתוח חלון PowerShell מתוך תיקיית החילוץ ולהשתמש בפקודות הבאות:')
for t in ['.\\pinger-setup.exe install --payload-dir .\\payload --profile full --yes', '.\\pinger-setup.exe status', '.\\pinger-setup.exe stop', '.\\pinger-setup.exe start', '.\\pinger-setup.exe uninstall --yes']:
    add_code(doc, t)

add_heading(doc, 'בדיקת קובץ ההורדה', 1)
add_body(doc, 'לפני ההתקנה אפשר להשוות את חתימת הקובץ לחתימה שבקובץ SHA256SUMS.txt:')
add_code(doc, 'Get-FileHash .\\pingo-offline-0.3.1-windows-amd64.zip -Algorithm SHA256')
add_body(doc, 'בהצלחה!')

doc.save(OUT)
print(OUT)
