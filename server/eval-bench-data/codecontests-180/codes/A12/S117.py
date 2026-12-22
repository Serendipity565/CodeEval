import sys
input=sys.stdin.readline
def update(inp,add,ar):
    global m
    n=m
    while(inp<n):
        ar[inp]+=add
        inp+=(inp&(-inp))
def summation(inp,ar):
    ans=0
    while(inp):
        ans+=ar[inp]
        inp-=(inp&(-inp))
    return ans
for _ in range(int(input())):
    n,m=map(int,input().split())
    br=list(map(int,input().split()))
    li=[]
    for i in range(m):
        li.append([br[i],i+1])
    li.sort(key=lambda x:[x[0],-x[1]])
    ans=0
    ar=[0]*(m+1)
    for i in range(m):
        seat=li[i][1]
        xx=summation(seat,ar)
        ans+=xx
        update(seat,1,ar)
    print(ans)
        
    