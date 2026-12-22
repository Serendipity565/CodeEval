

t = int(input())

res = []

for i in range(t):
    s2 = str(input())
    s = str(input())
    ans = 0
    for i in range(1, len(s)):
        ans += abs((ord(s[i]) - 96) - (ord(s[i-1]) - 96))
    res.append(ans)

for i in res:
    print(i)