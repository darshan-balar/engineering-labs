# Contention experiment: 100 clients race to update one row; only one wins per round.
# Compact Python 3 rewrite of the model in aws-samples/aws-arch-backoff-simulator (see REFERENCES.md).
# Run: python3 contention.py
import heapq,random,itertools
random.seed(1)
def d(): return abs(random.normalvariate(10,2))
def ex(n): return min(2000,5*2**n)
S={'none':lambda n,s:0,'expo':lambda n,s:ex(n),'equal':lambda n,s:ex(n)/2+random.uniform(0,ex(n)/2),'full':lambda n,s:random.uniform(0,ex(n)),'decorr':lambda n,s:min(2000,random.uniform(5,s*3))}
def run(N,f):
    c=itertools.count();q=[(d(),next(c),'r',i,0) for i in range(N)];heapq.heapify(q);v=calls=0;at=[0]*N;sl=[5]*N;t=0
    while q:
        t,_,k,i,x=heapq.heappop(q)
        if k=='r': heapq.heappush(q,(t+d()+d(),next(c),'w',i,v))
        else:
            calls+=1
            if x==v: v+=1;end=t
            else: at[i]+=1;sl[i]=f(at[i],sl[i]);heapq.heappush(q,(t+d()+sl[i]+d(),next(c),'r',i,0))
    return calls,end
for n,f in S.items():
    r=[run(100,f) for _ in range(100)];print(f"{n:8} writes={sum(a for a,_ in r)/100:7.0f}  time={sum(b for _,b in r)/100:7.0f}ms")
