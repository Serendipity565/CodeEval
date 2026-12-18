for _ in range(int(input())):
    s = input()
    n = len(s)
    ans = 0
    for i in range(1,27):
        vis = [False for i in range(n)]
        mapper = {}
        cnt = 0
        for j in range(n):
            if s[j] in mapper:
                pass
            else:
                vis[j] = True
                mapper[s[j]] = 1
                cnt+=1
                if cnt==i:
                    break
        if cnt!=i:
            break
        else:
            count = 0
            for j in range(n):
                if vis[j]==False:
                    vis[j] = True
                    count+=1
                    if count==i:
                        break
            if count==i:
                ans = max(ans,i)
    print(ans)