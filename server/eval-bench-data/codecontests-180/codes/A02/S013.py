import sys
from collections import defaultdict
 
test = int(sys.stdin.readline())

for _ in range(test):
    n = int(sys.stdin.readline())
    arr = list(map(int, sys.stdin.readline().split()))

    is_dead = False
    height = 1

    for i in range(n):
        if i - 1 >= 0 and arr[i-1] == 0 and arr[i] == 0:
            is_dead = True
            break
        elif i - 1 >= 0 and arr[i-1] == 1 and arr[i] == 1:
            height += 5
        elif arr[i] == 1:
            height += 1

    if is_dead:
        print(-1)
    else:
        print(height)
        
