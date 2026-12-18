for _ in range(int(input())):
    n=int(input())
    arr=list(map(str,input().split()))
    arr="".join(arr)
    print(max(-1,1+arr.count("11")*4+arr.count("1")-arr.count("00")*100000000000000000))