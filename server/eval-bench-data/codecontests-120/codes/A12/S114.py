import sys;input=sys.stdin.readline
for i in range(int(input())):
    k=0
    n,m=map(int,input().split())
    l=[*map(int,input().split())]
    s=[0]*m
    gg=sorted(l,reverse=1)
    for i in range(m):
        s[m-gg.index(l[i])-1]=1
        k+=s[:m-gg.index(l[i])-1].count(1)
        gg[gg.index(l[i])]=-1
    print(k)
