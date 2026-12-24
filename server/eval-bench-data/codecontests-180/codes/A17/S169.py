t = int(input())
for xx in range(t):
    [n, m] = [int(x) for x in input().split()]
    a = [int(x) for x in input().split()]
    na = []
    for i in range(len(a)):
        na.append((a[i], -1*(i+1)))

    na.sort()
    seats = []
    for i in range(len(na)):
        seats.append(-1*na[i][1])

    def mergeSort(s, l, r):
        if(l>=r):
            return 0
        m = (l+r)//2
        ca = mergeSort(s, l, m)
        cb = mergeSort(s, m+1, r)
        a = s[l:m+1]
        b = s[m+1:r+1]
        count = 0
        i = 0
        j = 0
        c = []
        while(i< len(a) and j<len(b)):
            if(a[i] <= b[j]):
                c.append(a[i])
                i+=1
                count+=j
            else:
                c.append(b[j])
                j+=1
        while(i<len(a)):
            c.append(a[i])
            i+=1
            count+=j
        while(j<len(b)):
            c.append(b[j])
            j+=1
        return ca + cb + count


    def helper(s):
        s.reverse()
        return mergeSort(s, 0, len(s) - 1)

    print(helper(seats))