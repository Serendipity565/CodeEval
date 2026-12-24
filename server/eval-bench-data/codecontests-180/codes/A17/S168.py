from collections import defaultdict, Counter
from math import ceil

test = int(input())
for t in range(test):
    n, m = map(int, input().split())
    arr = [0] + list(map(int, input().split()))
    res = [0]*(m+1)
    
    f1 = Counter(arr)
    a = [(arr[i], i) for i in range(1, m+1)]
    a.sort()

    f2 = {a[i]: i+1 for i in range(len(a))}
    
    ans = 0
    for i in range(1, m+1):
        di = f2[(arr[i], i)]
        cnt = 0
        for j in range(1, di):
            if res[j] != 0:
                cnt += 1
                
        ans += cnt
        res[di + f1[arr[i]] - 1] = 1
        f1[arr[i]] -= 1
    
    print(ans)