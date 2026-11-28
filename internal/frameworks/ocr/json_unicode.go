package ocr

import "danny.vn/trachuan/internal/jsonstrict"

func validJSONUnicode(data []byte) bool { return jsonstrict.ValidUnicode(data) }
