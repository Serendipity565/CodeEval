import java.util.*;
import java.lang.*;
import java.io.*;
public class Main
{
	public static void main (String[] args) throws java.lang.Exception
	{
	    Scanner sc=new Scanner(System.in);
	   // BufferedReader br=new BufferedReader(new InputStreamReader(System.in));
	    int t=1;
	    t=sc.nextInt();
	    //int t=Integer.parseInt(br.readLine());
	    while(--t>=0){
	        int n=sc.nextInt();
	        int a[]=new int[n];
	        for(int i=0;i<n;i++)a[i]=sc.nextInt();
	        
	        int cnt=0;
	        int p=a[n-1];
	        for(int i=n-1;i>=0;i--){
	          if(a[i]>p){
	            p=a[i];
	            cnt++;
	          }
	        }
	        System.out.println(cnt);
	    }
	    
	}
}