import sys
def II():
	return int(sys.stdin.readline())
 
def LI():
	return list(map(int, sys.stdin.readline().split()))
 
def MI():
	return map(int, sys.stdin.readline().split())
 
def SI():
	return sys.stdin.readline().strip()
 
def C(n, k, mod):
    return (FACT(n,mod) * pow((FACT(k,mod)*FACT(n-k,mod))%mod,mod-2, mod))%mod
 
def lcm(a,b):
    return abs(a*b) // math.gcd(a, b)

for _ in range(II()):
	n = II()
	a = LI()
	one = a.count(1)
	zer = a.count(0)
	print((2**zer)*one)