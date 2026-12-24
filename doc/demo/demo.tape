# VHS Demo for qo
# Run: make demo

Output demo.gif

Set Shell "zsh"
Set FontSize 18
Set FontFamily "Menlo"
Set Width 1000
Set Height 640
Set Padding 24
Set TypingSpeed 45ms
Set Theme {"name": "Github Dark", "black": "#000000", "red": "#f78166", "green": "#56d364", "yellow": "#e3b341", "blue": "#6ca4f8", "magenta": "#db61a2", "cyan": "#2b7489", "white": "#ffffff", "brightBlack": "#4d4d4d", "brightRed": "#f78166", "brightGreen": "#56d364", "brightYellow": "#e3b341", "brightBlue": "#6ca4f8", "brightMagenta": "#db61a2", "brightCyan": "#2b7489", "brightWhite": "#ffffff", "background": "#101216", "foreground": "#8b949e", "selection": "#3b5070", "cursor": "#a5d6ff"}
Set WindowBar Colorful
Set BorderRadius 12
Set Margin 16

# Open a JSON file and a CSV file together
Sleep 500ms
Type "qo data/orders.csv data/users.json"
Sleep 700ms
Enter
Sleep 1.5s

# Look around: rows, then columns
Ctrl+U
Type "SELECT * FROM orders"
Sleep 300ms
Enter
Sleep 1s
Tab
Sleep 600ms
Down@60ms 28
Sleep 500ms
Right@250ms 7
Sleep 1.2s

# Write a query across lines
Tab
Sleep 400ms
Ctrl+U
Type "SELECT u.city, SUM(o.price * o.quantity) AS sales"
Alt+Enter
Type "FROM orders o JOIN users u ON u.id = o.user_id"
Alt+Enter
Type "GROUP BY u.city ORDER BY sales DESC"
Sleep 600ms
Enter
Sleep 2.5s

# Leave with the result
Escape
Sleep 2.5s

# Pipe it
Type "clear"
Enter
Type `cat data/users.json | qo -o table -q "SELECT name FROM tmp WHERE age < 30"`
Sleep 600ms
Enter
Sleep 3.5s
