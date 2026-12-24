
from bisect import bisect_left as bl
from bisect import bisect_right as br
from heapq import heappush,heappop
import math
from collections import *
from functools import reduce,cmp_to_key,lru_cache
import io, os
input = io.BytesIO(os.read(0,os.fstat(0).st_size)).readline
# import sys
# input = sys.stdin.readline
 
M = mod = 10**9 + 7 
def factors(n):return sorted(set(reduce(list.__add__, ([i, n//i] for i in range(1, int(n**0.5) + 1) if n % i == 0))))
def inv_mod(n):return pow(n, mod - 2, mod)
 
def li():return [int(i) for i in input().rstrip().split()]
def st():return str(input().rstrip())[2:-1]
def val():return int(input().rstrip())
def li2():return [str(i)[2:-1] for i in input().rstrip().split()]
def li3():return [int(i) for i in st()]


cnt = l = n = k = l2 = 0
finalans = currans = 0
def check(tot):
    global cnt, l, n, k, l2, currans, finalans

    currans = [set() for i in range(k)]

    pointer = 0
    for i in l2:
        if i not in currans[pointer % k]:
            currans[pointer % k].add(i)
            pointer += 1
            looprun = 0
            while len(currans[pointer % k]) == tot:
                looprun += 1
                pointer += 1
                if looprun > k:break
            if looprun > k:break
        else:continue





    if min(len(i) for i in currans) < tot:return 0
    finalans = [list(i) for i in currans]
    return 1

for _ in range(val()):
    # n = val()
    k = 2

    l = st()
    n = len(l)
    l2 = sorted(l)
    index = defaultdict(list)
    for i in range(n):
        index[l[i]].append(i)


    cnt = Counter(l)
    l1 = sorted(cnt.values(), reverse = 1)

    low = 0
    high = n
    while low <= high:
        mid = (low + high) >> 1
        if check(mid):
            low = mid + 1
        else:high = mid - 1
    
    ans = [0] * n

    if len(finalans[0]) != 0:
            
        for i in range(k):
            for j in finalans[i]:
                ans[index[j].pop()] = i + 1
    # print(*l)
    print(len(finalans[-1]))

