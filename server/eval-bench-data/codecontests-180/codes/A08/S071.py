# cook your dish here
from collections import Counter
from sys import stdin, stdout
import math

# stdin.readline()
# map(int, stdin.readline().split())
# list(map(int, stdin.readline().split()))

for _ in range(int(stdin.readline())):
    l=list(input())

    a=Counter(l)

    ans=0

    for i in a:
        if a[i]>=2:
            ans+=2
        else:
            ans+=1
    
    print(ans//2)

    