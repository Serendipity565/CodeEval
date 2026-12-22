from sys import stdin, stdout
rd = lambda: list(map(int, stdin.readline().split()))
rds = lambda: stdin.readline().rstrip()
ii = lambda: int(stdin.readline())
INF = 1 << 62
mod = 10**9 + 7


for _ in range(ii()):
    h = 1
    n = ii()
    ar = rd()

    zs = 0
    ones = 0
    flag = None
    for x in ar:
        if flag is None:
            flag = x
        
        if x:
            if flag: # 1 -> 1
                ones += 1
            else: # 0 -> 1
                zs = 0
                flag = 1
                ones = 1
        else:
            if flag: # 1 -> 0
                flag = 0
                # update res
                h += 1 + (ones - 1)*5
                zs += 1
            else: # 0 -> 0
                zs += 1
                if zs == 2:
                    h = -1
                    break
    
    if flag:
        h += 1 + (ones - 1)*5
    
    print(h)

#stdout.write(' '.join(map(str, ar)))
#stdout.write(f'{res}')

