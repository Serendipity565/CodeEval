import java.util.Arrays;
import java.util.Scanner;

import javax.naming.ldap.SortControl;

public class Main
{
 public static void main(String[] args)
 {
  Scanner in=new Scanner(System.in);
  int t=in.nextInt();
  while(t-->0)
  {
	  int n=in.nextInt();
	  int m=in.nextInt();
	  int shuru[]=new int[m];
	  for(int i=0;i<m;i++)
	  {
		  int d=in.nextInt();
		  shuru[i]=d;
	  }
	  int sum=0;
	  for(int i=1;i<m;i++)
	  {
		  for(int j=i;j>=0;j--)
		  {
			  if(shuru[i]>shuru[j])
			  {
				  sum++;
			  }
		  }
	  }
	  System.out.println(sum);
	  
	  
  }
 }
} 