# Recording of the intop demo for the README. Render with:
#   go build -o intop ./cmd/intop && vhs demo.tape
# Data is fictional and generated locally.

Output docs/demo.gif

Set Shell "bash"
Set FontSize 14
Set Width 1280
Set Height 720
Set Padding 12
Set TypingSpeed 60ms

Hide
Type "./intop --demo --seed 42 --interval 2s"
Enter
Sleep 1.5s
Show

Sleep 3s
# Errors only.
Type "e"
Sleep 2s
Down
Sleep 1s
# Messages of the selected failure, then headers (masked).
Enter
Sleep 2.5s
Type "h"
Sleep 2.5s
Escape
Sleep 1s
# Back to everything, filter by integration.
Type "e"
Sleep 1s
Type "/"
Sleep 0.5s
Type "slack"
Enter
Sleep 3s
Type "c"
Sleep 2s
# Connections: broken ones first, end users hidden until u.
Tab
Sleep 2.5s
Type "u"
Sleep 2s
Type "u"
# Operations of the selected broken connection.
Enter
Sleep 3s
Type "q"
