package browser

import "win7harness/internal/browser/internal/cdpwire"

type wsConn = cdpwire.Socket

var dialWS = cdpwire.DialSocket
