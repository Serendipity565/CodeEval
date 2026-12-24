for i in range(int(input())):
    n=int(input())
    a=input().split()
    print(a.count('1')*(2**a.count('0')))