/******************************************************************************

Welcome to GDB Online.
GDB online is an online compiler and debugger tool for C, C++, Python, Java, PHP, Ruby, Perl,
C#, VB, Swift, Pascal, Fortran, Haskell, Objective-C, Assembly, HTML, CSS, JS, SQLite, Prolog.
Code, Compile, Run and Debug online from anywhere in world.

*******************************************************************************/
import java.util.*;
public class Main
{
	public static void main(String[] args) {
		Scanner sc=new Scanner(System.in);
		int t=sc.nextInt();
		while(t-->0){
		 
		    int n=sc.nextInt();
		    ArrayList<Integer> arr=new ArrayList<>();
		    for(int i=0;i<n;i++){
		        int cc=sc.nextInt();
		        arr.add(cc);
		    }
		  
		    boolean p=true;
		    int k=0;
		    while(p){
		         int x=arr.get(n-1);
		         int lc=0;
		         int rc=0;
		         int check=0;
		         ArrayList<Integer> left=new ArrayList<>();
		          ArrayList<Integer> combine=new ArrayList<>();
		       ArrayList<Integer> right=new ArrayList<>();
		    for(int i=0;i<arr.size();i++){
		      
		        if(arr.get(i)<=x){
		            left.add(arr.get(i));
		            lc++;
		        }
		        else if(arr.get(i)>x){
		            right.add(arr.get(i));
		            rc++;
		        }
		        
		        
		    }
		    
		    for(int i=0;i<left.size();i++){
		        combine.add(left.get(i));
		    }
		    for(int i=0;i<right.size();i++){
		        combine.add(right.get(i));
		    }
		    for(int i=0;i<arr.size();i++){
		        if(arr.get(i)==combine.get(i)){
		            check++;
		        }
		    }
		    if(check==n){
		     System.out.println(k);
		     p=false;
		    }
		    arr=combine;
		    k++;
		    }
		    
		}
	}
}
