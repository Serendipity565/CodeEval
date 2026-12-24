import sys; read = lambda : sys.stdin.readline()
from bisect import bisect_left

for _ in range(int(read())):
    n, m = map(int, read().split())
    a = list(map(int, read().split()))

    khaali = []; ans = 0
    for num in a:
        idx = bisect_left(khaali,num)
        khaali.insert(idx, num)
        ans += idx
    print(ans)