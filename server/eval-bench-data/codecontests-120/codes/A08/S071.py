import sys, array, bisect, collections, heapq, itertools, math, functools
sys.setrecursionlimit(100000)

def _r(): return sys.stdin.buffer.readline()
def rs(): return _r().decode('ascii').strip()
def rn(): return int(_r())
def rnt(): return tuple(map(int, _r().split()))
def rnl(): return list(rnt())
def rna(): return array.array('q', rnt())
def pnl(l): print(' '.join(map(str, l)))

def solve(n, a):
    sol = 0
    m = a[-1]
    for i in range(n-2, -1, -1):
        if a[i] > m:
            sol += 1
            m = a[i]
    return sol

for _ in range(rn()):
    n = rn()
    a = rnl()
    print(solve(n, a))