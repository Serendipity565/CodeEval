for _ in range(int(input())):

	st=input()
	alpha=['a','b','c','d','e','f','g','h','i','j','k','l','m','n','o','p','q','r','s','t','u' ,'v','w','x','y','z']
	ans=0

	for i in alpha:
		ans+=min(2,st.count(i))

	print(ans//2)