import sys
import heapq
from collections import defaultdict
import re
import math
input=sys.stdin.readline

t=int(input())
for i1 in range(1,t+1):
    s=input().strip()
    d={}
    for i in s:
        if i in d:
            d[i]+=1
        else:
            d[i]=1
    cnt=0
    for i in d:
        if d[i]>2:
            cnt+=2
        else:
            cnt+=d[i]
    print(cnt//2)