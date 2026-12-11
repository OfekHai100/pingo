// Hebrew UI text. Subprocess log output (pinger-setup.exe's own stdout,
// e.g. "[1/8] Creating install/data directories...") is deliberately left in
// English -- that's the underlying CLI tool's own technical output, not this
// window's UI, and translating it would mean touching well-tested installer
// code far outside this GUI's scope.
package main

const (
	strWindowTitle = "התקנת Pingo"
	// Caption under the wordmark in the banner -- the logo already says
	// "Pingo", so this says what this particular program is instead.
	strHeading = "אשף ההתקנה"
	strCredit  = "פותח על ידי אופק חיימוביץ"

	strAction    = "פעולה:"
	strInstall   = "התקנה"
	strUninstall = "הסרה"

	strGroupAction    = "מה ברצונכם לעשות?"
	strGroupInstall   = "הגדרות התקנה"
	strGroupUninstall = "הגדרות הסרה"

	strInstallHint   = "התקנת Pingo על מחשב זה"
	strUninstallHint = "הסרת Pingo ממחשב זה"

	strUninstallIntro   = "פעולה זו תעצור את Pingo ותסיר אותו מהמחשב."
	strUninstallDirLabel = "תיקיית ההתקנה להסרה (ריק = ברירת מחדל):"
	strPurgeDataHint    = "שימו לב: מחיקת הנתונים כוללת את כל היסטוריית הניטור והדוחות."
	strKeepDataHint     = "אם לא תסמנו - הנתונים יישמרו וניתן יהיה להתקין מחדש מעליהם."

	strAppFilesLabel = "תיקיית קבצי האפליקציה (ריק = ברירת מחדל):"
	strDataDirLabel  = "תיקיית הנתונים (ריק = ברירת מחדל):"
	strBrowse        = "עיון..."

	strAdoptData = "לתיקייה זו כבר יש נתוני Pingo - השתמשו בהם מחדש"

	strProfileLabel   = "פרופיל:"
	strProfileFull    = "מלא (מומלץ)"
	strProfileMinimal = "מינימלי"

	strAdminUserLabel = "שם משתמש למנהל:"
	strAdminPassLabel = "סיסמה למנהל:"
	strErrPasswordTooShort = "הסיסמה קצרה מדי (נדרשים 5 תווים לפחות)."

	strPurgeData = "מחיקת כל הנתונים בעת ההסרה (בלתי הפיך)"

	strActionButtonInstall   = "התקן"
	strActionButtonUninstall = "הסר"

	strLogLabel = "יומן פעולות:"

	// Latin-first on purpose: this line is dominated by the URL itself, and
	// a leading Hebrew word would push the address to the far side of the
	// label in this RTL-mirrored window, away from where the eye lands.
	strUrlPrefix = "Pingo   >   "

	strStatusReady   = "מוכן."
	strStatusWorking = "פועל... זה עשוי לקחת דקה או שתיים."
	strStatusMarquee = "פועל... נא להמתין, זה עשוי לקחת רגע."
	strStatusDone    = "הושלם."
	strStatusFailed  = "נכשל - ראו את היומן למטה."

	strErrOwnLocation    = "לא ניתן היה לאתר את מיקום התוכנית:\n"
	strErrMissingSetup   = "קבצי ההתקנה חסרים.\n\nהיה צפוי למצוא את הקובץ pinger-setup.exe באותה תיקייה:\n"
	strErrMissingPayload = "קבצי ההתקנה חסרים.\n\nהיה צפוי למצוא תיקיית payload באותה תיקייה:\n"
	strErrGeneric        = "ERROR: "

	fontFace = "Segoe UI"
)
