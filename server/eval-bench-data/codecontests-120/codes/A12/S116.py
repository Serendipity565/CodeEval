
class segt:
    def __init__(self,n):
        self.bp = 1
        while(self.bp < n):
            self.bp <<= 1
        
        self.heap = [0]*(2*self.bp)

    def add(self,idx):
        idx += self.bp
        self.heap[idx] = 1
        while(idx > 0):
            idx//= 2
            self.heap[idx] = self.heap[idx*2] + self.heap[idx*2+1]
    
    def q(self,l,r):
        l+=self.bp
        r+=self.bp
        ans = 0
        while(r>=l):
            if l & 1:
                ans += self.heap[l]
                l+=1
            if not (r & 1):
                ans += self.heap[r]
                r-=1
            
            l //= 2
            r //= 2
        return ans

t = int(input())
for _ in range(t):
    n,m = map(int,input().split())

    eyes = list(map(int,input().split()))
    e2 = [[eyes[i],i] for i in range(n*m)]
    e2 = sorted(e2,key=lambda x: (x[0],x[1]))

    cnt = dict()

    for el in e2:
        if el[0] in cnt:
            cnt[el[0]] += 1
        else:
            cnt[el[0]] = 1

    # row overflow? all first row peps come all the way up to second row?, not better to read in so to place the others then first?
    # no ordere is locked, 1 to nm, so we jsut have to assign people their palces


    seats = [[0 for i in range(m)] for j in range(n)]

    rs = set()
    d = dict()

    ptr = 0
    for r in range(n):
        for c in range(m):
            el = e2[ptr]
            if not el[0] in rs: 
                d[el[0]] = list()
            
            seats[r][c] = id
            rs.add(el[0])
            d[el[0]].append(ptr+1)

            ptr += 1

    # rev toards m multiples dict

    order = dict()

    for ky in d.keys():

        order[ky] = list()
        stop = 0 #stop inklusive
        for i in range(len(d[ky])):
            if d[ky][i] % m == 0 or i == len(d[ky])-1:
                for j in range(i,stop-1,-1):
                    order[ky].append(d[ky][j])
                stop = i+1

    #print(order)
    for ky in order.keys():
        order[ky].reverse()

    # n rows so n seg
    segts = dict()
    for i in range(n):
        segts[i] = segt(m)


    anse = 0
    for el in eyes:
        place = order[el].pop()
        # place = xq + r
        q = (place-1) // m

        anse += segts[q].q(0,(place-1)%m)
        segts[q].add((place-1)%m)
    
    print(anse)

'''
7
3 2
1 1 2 2 3 3

'''