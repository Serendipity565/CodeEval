t = int(input())
for i in range (t):
    s = input()
    ans = 0
    for x in range(1,len(s)):
        ans +=abs(ord(s[x-1])-ord(s[x]))
    print(ans)
