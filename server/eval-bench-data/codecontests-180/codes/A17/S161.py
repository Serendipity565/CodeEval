from sys import stdin
from bisect import bisect, insort

for testcase in range(int(stdin.readline())):
    n, m = map(int, stdin.readline().split())
    sights = list(map(int, stdin.readline().split()))

    sightIndices = {}
    for index in range(n*m):
        if sights[index] in sightIndices: sightIndices[sights[index]].append(index)
        else: sightIndices[sights[index]] = [index]
    
    sightsOrder = sorted(sightIndices)
    seatingOrderByIndices = []
    
    for sight in sightsOrder:
        seatingOrderByIndices.extend(sightIndices[sight][::-1])
    
    occupiedSeats = []
    inconvenience = 0
    for seating in seatingOrderByIndices:
        inconvenience += bisect(occupiedSeats, seating)
        insort(occupiedSeats, seating)
    
    print(inconvenience)