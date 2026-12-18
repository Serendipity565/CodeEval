t = int(input())
sum = 0
for i in range(t):
    s = input()
    r = input()
    if (len(r)==1):
        sum = 0
        print(sum)
    else:
        for i in range(len(r)-1):
            sum = sum + abs(s.index(r[i+1])-s.index(r[i]))
        print(sum)
