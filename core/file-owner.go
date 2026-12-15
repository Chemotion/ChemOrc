package core

// OwnedByCurrentUser reports whether a file belongs to the user running
// chemOrc (platform-specific; a variable so tests can play root's files).
var OwnedByCurrentUser = ownedByCurrentUserOS
