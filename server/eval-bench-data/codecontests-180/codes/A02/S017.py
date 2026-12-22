from collections import Counter
from math import ceil,floor,log2,gcd
import bisect as bs
#sorted(x.items(), key=lambda item: item[1])
import sys
input = sys.stdin.readline
inp_lis = lambda: list(map(int, input().split()))      
inp_multi=lambda: map(int,input().split())
inp_int=lambda: int(input().strip())





for _ in range(int(input().strip())):
    n=inp_int()
    a=inp_lis()
    c=1
    d=0
    for i in range(n):
        if d==2:
            print(-1)
            break
        
        if a[i]==1:
            d=0
            
            if i!=0 and a[i-1]==1:
                # print(i)
                c+=5
            else:
                c+=1
        else:
            
            d+=1
                    
    if d!=2:
        print(c)
    
         
    