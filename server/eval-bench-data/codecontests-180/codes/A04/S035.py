for _ in range(int(input())):
    a=input()
    s=input()
    t=0
    for i in range(1,len(s)):t+=abs(a.index(s[i-1])-a.index(s[i]))
    print(t)