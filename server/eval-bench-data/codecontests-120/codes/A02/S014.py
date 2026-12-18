for _ in range(int(input())):
    n=int(input()); ans=1;
    l=list(map(int,input().split()));
    ans+=l[0];
    for i in range(1,n):
        if((l[i]+l[i-1])==2): ans+=5; continue;
        if(l[i]==1): ans+=1; continue;
        if(l[i]==0 and l[i-1]==0): ans=-1; break;
    print(ans)
        
