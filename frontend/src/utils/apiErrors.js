const errorMap = {
  // device_handlers.go
  'panel_id required': 'נדרש מזהה פאנל',
  'invalid panel_id': 'מזהה פאנל לא תקין',
  'failed to list devices': 'שגיאה בטעינת ההתקנים',
  'device not found': 'התקן לא נמצא',
  'failed to get device': 'שגיאה בטעינת ההתקן',
  'invalid ip': 'כתובת IP לא תקינה',
  'invalid device type': 'סוג התקן לא תקין',
  'cannot create device in panel owned by another user': 'לא ניתן ליצור התקן בפאנל של משתמש אחר',
  'כבר קיים מכשיר בשם זה בפאנל': 'כבר קיים מכשיר בשם זה בפאנל',
  'כבר קיים מכשיר עם כתובת IP זו בפאנל': 'כבר קיים מכשיר עם כתובת IP זו בפאנל',
  'failed to create device': 'שגיאה ביצירת ההתקן',
  'failed to update device': 'שגיאה בעדכון ההתקן',
  'cannot move device to panel owned by another user': 'לא ניתן להעביר התקן לפאנל של משתמש אחר',
  'failed to delete device': 'שגיאה במחיקת ההתקן',
  'invalid source_panel_id': 'מזהה פאנל מקור לא תקין',
  'invalid target_panel_id': 'מזהה פאנל יעד לא תקין',
  'target not found': 'יעד לא נמצא',
  'failed to get target': 'שגיאה בטעינת היעד',
  'failed to trace route': 'שגיאה במעקב אחר הנתיב',

  // dashboard_handlers.go
  'failed to list dashboards': 'שגיאה בטעינת לוחות הבקרה',
  'dashboard not found': 'לוח בקרה לא נמצא',
  'failed to get dashboard': 'שגיאה בטעינת לוח הבקרה',
  'failed to create dashboard': 'שגיאה ביצירת לוח הבקרה',
  'failed to update dashboard': 'שגיאה בעדכון לוח הבקרה',
  'failed to delete dashboard': 'שגיאה במחיקת לוח הבקרה',
  'panel not found': 'פאנל לא נמצא',
  'failed to get panel': 'שגיאה בטעינת הפאנל',
  'failed to create panel': 'שגיאה ביצירת הפאנל',
  'failed to update panel': 'שגיאה בעדכון הפאנל',
  'failed to delete panel': 'שגיאה במחיקת הפאנל',
  'failed to copy panel': 'שגיאה בהעתקת הפאנל',
  'target dashboard not found': 'לוח בקרה יעד לא נמצא',
  'failed to check access': 'שגיאה בבדיקת הרשאה',

  // share_handlers.go
  'failed to list users': 'שגיאה בטעינת המשתמשים',
  'failed to list shares': 'שגיאה בטעינת השיתופים',
  'failed to list shared dashboards': 'שגיאה בטעינת לוחות הבקרה המשותפים',
  'cannot share with yourself': 'לא ניתן לשתף עם עצמך',
  'failed to create share': 'שגיאה ביצירת השיתוף',
  'invalid shareId': 'מזהה שיתוף לא תקין',
  'share not found': 'שיתוף לא נמצא',
  'unknown entity type': 'סוג ישות לא מוכר',
  'not found': 'לא נמצא',
  'db error': 'שגיאת מסד נתונים',

  // auth_handlers.go
  'invalid credentials': 'שם משתמש או סיסמה שגויים',
  'internal error': 'שגיאה פנימית בשרת',
  'failed to generate token': 'שגיאה ביצירת אסימון הזדהות',
  'account pending admin approval': 'החשבון ממתין לאישור מנהל',
  'username already taken': 'שם המשתמש כבר תפוס',
  'failed to load profile': 'שגיאה בטעינת הפרופיל',

  // alert_handlers.go
  'failed to list alerts': 'שגיאה בטעינת ההתראות',
  'failed to load status change summary': 'שגיאה בטעינת סיכום שינויי הסטטוס',
  'failed to create log': 'שגיאה ביצירת הרשומה',
  'failed to query': 'שגיאה בביצוע השאילתה',

  // report_handlers.go / admin handlers
  "invalid request, expected {week: 'YYYY-Www'}": "בקשה לא תקינה, נדרש פורמט: {week: 'YYYY-Www'}",
  'failed to generate report': 'שגיאה ביצירת הדוח',
  'invalid report id': 'מזהה דוח לא תקין',
  'report not found': 'דוח לא נמצא',
  'failed to list pending registrations': 'שגיאה בטעינת בקשות ההרשמה',
  'failed to approve user': 'שגיאה באישור המשתמש',
  'failed to reject user': 'שגיאה בדחיית המשתמש',
  'failed to load history': 'שגיאה בטעינת ההיסטוריה',
  'pending users must be approved before promotion': 'יש לאשר את המשתמש לפני קידומו',
  'user not found': 'משתמש לא נמצא',
  'failed to load user': 'שגיאה בטעינת המשתמש',
  'failed to promote user': 'שגיאה בקידום המשתמש',
  'password fields are required': 'יש למלא את שני שדות הסיסמה',
  'passwords do not match': 'הסיסמאות אינן תואמות',
  'incorrect password': 'הסיסמה שגויה',
  'failed to verify identity': 'שגיאה באימות זהות',
  'user is already an admin': 'המשתמש כבר מנהל',
  'user is an admin and cannot be deleted': 'לא ניתן למחוק חשבון מנהל',
  'failed to delete user': 'שגיאה במחיקת המשתמש',

  // history_handlers.go
  'invalid entity_type': 'סוג ישות לא תקין',
  'invalid action_type': 'סוג פעולה לא תקין',
  'failed to list history': 'שגיאה בטעינת ההיסטוריה',

  // password_reset_handlers.go
  'password is required': 'נדרשת סיסמה',
  'request not found or already resolved': 'הבקשה לא נמצאה או כבר טופלה',

  // shared
  'invalid id': 'מזהה לא תקין',
  'invalid request': 'בקשה לא תקינה',
  'name is required': 'שם הוא שדה חובה',
  'access denied': 'גישה נדחתה',
  'failed to update notifications': 'שגיאה בעדכון הגדרות ההתראות',
}

export function translateApiError(err, fallback) {
  const raw = err?.response?.data?.error || err?.response?.data?.message
  if (raw && errorMap[raw]) return errorMap[raw]
  return fallback
}
