
import java.util.*;
import java.util.concurrent.LinkedTransferQueue;

//import javax.swing.plaf.basic.BasicInternalFrameTitlePane.SystemMenuBar;

import java.lang.*;
import java.io.*;

public class Main
{
 public static class FastReader {

		BufferedReader b;
		StringTokenizer s;
		public FastReader() {
			b=new BufferedReader(new InputStreamReader(System.in));
		}
		String next() {
			while(s==null ||!s.hasMoreElements()) {
				try {
					s=new StringTokenizer(b.readLine());
				}
				catch(IOException e) {
					e.printStackTrace();
				}
			}
			return s.nextToken();
		}
		public int nextInt() {
			return Integer.parseInt(next());
		}
		public long nextLong() {
			return Long.parseLong(next());
		}
		public double nextDouble() {
			return Double.parseDouble(next());
		}
		
		String nextLine() {
			String str="";
			try {
				str=b.readLine();
			}
			catch(IOException e) {
				e.printStackTrace();
			}
			return str;
		}
		boolean hasNext() {
		    if (s != null && s.hasMoreTokens()) {
		        return true;
		    }
		    String tmp;
		    try {
		        b.mark(1000);
		        tmp = b.readLine();
		        if (tmp == null) {
		            return false;
		        }
		        b.reset();
		    } catch (IOException e) {
		        return false;
		    }
		    return true;
		}
	
}
 /*static int LEN = 10000000;
 int lp[]=new int[LEN+1];
 List<Inter>
 public void sieve()
 {
	 for (int i=2; i <= N; ++i) {
		    if (lp[i] == 0) {
		        lp[i] = i;
		        pr.push_back(i);
		    }
		    for (int j=0; j < (int)pr.size() && pr[j] <= lp[i] && i*pr[j] <= N; ++j) {
		        lp[i * pr[j]] = pr[j];
		    }
		}
 }*/
 
 public static long gcd(long a,long b) {if(a==0)return b; return gcd(b%a,a);}
 public static int gcd(int a,int b) {if(a==0)return b; return gcd(b%a,a);};
 
 static int power(int x, int y){
     if (y == 0)
         return 1;
     else if (y % 2 == 0)
         return power(x, y / 2) * power(x, y / 2);
     else
         return x * power(x, y / 2) * power(x, y / 2);
 }
 
 static long power(long x , long y)
 {
	 if (y == 0)
         return 1;
     else if (y % 2 == 0)
         return power(x, y / 2) * power(x, y / 2);
     else
         return x * power(x, y / 2) * power(x, y / 2);
 }
 	
 	static int rank[];
 	static int parent[];
 	
 	static int findpar(int x)
 	{
 		if(x==parent[x])
 			return x;
 		
 		return parent[x]=findpar(parent[x]);
 	}
 	
 	static void union(int u,int v)
 	{
 		int x=findpar(u);
 		int y=findpar(v);
 		
 		if(x==y)
 			return;
 		
 		if(rank[x]>rank[y])
 		{
 			parent[y]=x;
 		}
 		else
 			if(rank[y]>rank[x])
 			{
 				parent[x]=y;
 			}
 			else
 			{
 				parent[y]=x;
 				rank[x]++;
 			}
 		
 			
 	}
 	
 	static boolean dfs(int i,boolean visited[],List<List<Integer>>adj)
 	{
 		visited[i]=true;
 		
 		if(adj.get(i).size()!=2)
 			return false;
 		
 		for(int it:adj.get(i))
 		{
 			if(!visited[it])
 			{
 				if(!dfs(it,visited,adj))
 					return false;
 			}
 		}
 		return true;
 	}
	
	public static void main (String[] args) throws java.lang.Exception
	{
		
		
		long mod=1000000007;
		
		FastReader in=new FastReader();
		if(in.hasNext()){
		  
		if(in.hasNext()){
		
		BufferedWriter log = new BufferedWriter(new OutputStreamWriter(System.out));
		
		
		int test=in.nextInt();
		
		outer:while(test-->0)
		{
			int n=in.nextInt();
			
			int arr[]=new int[n];
			
			for(int i=0;i<n;i++)
			{
				arr[i]=in.nextInt();
			}
			
			int c=0;
			int tmax=0;
			
			int max=arr[n-1];
			
			for(int i=n-2;i>=0;i--)
			{
				
				if(arr[i]>max)
				{
					max=arr[i];
					c++;
				}
				if(arr[i]==tmax)
					break;
			}
			
			System.out.println(c);
		}
		}
		
	}
}
}



	

